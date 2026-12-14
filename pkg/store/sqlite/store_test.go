package sqlite

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"github.com/shopspring/decimal"

	"github.com/openpaygate/openpaygate/pkg/domain"
)

func TestSQLiteStore_FingerprintUniqueAndOutbox(t *testing.T) {
	ctx := context.Background()
	dbPath := filepath.Join(t.TempDir(), "test.db")

	st, err := Open(ctx, dbPath)
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	defer func() { _ = st.Close() }()

	if err := st.Migrate(ctx); err != nil {
		t.Fatalf("migrate sqlite: %v", err)
	}

	// Seed a project directly for FK satisfaction.
	_, err = st.writeDB.ExecContext(ctx, `
		INSERT INTO projects (id, tenant_id, name, api_key, api_secret_enc)
		VALUES ('proj_1', 'default', 'Demo', 'pk_test', 'enc_secret')`)
	if err != nil {
		t.Fatalf("seed project: %v", err)
	}

	now := time.Now().UTC()
	o1 := &domain.Order{
		ID:                    "ord_1",
		TenantID:              "default",
		ProjectID:             "proj_1",
		MerchantOrderID:       "M-001",
		IdempotencyKey:        "idem-1",
		CheckoutToken:         "chk_1",
		FiatCurrency:          "USD",
		FiatAmount:            decimal.RequireFromString("19.90"),
		LockedRate:            decimal.RequireFromString("1.00"),
		Chain:                 "tron",
		Asset:                 "USDT",
		ReceiveAddress:        "TR7NHqjeKQxGTCi8q8ZY4pL8otSzgjLj6t",
		ExpectedAmount:        decimal.RequireFromString("19.9037"),
		PaidAmount:            decimal.Zero,
		RequiredConfirmations: 19,
		Status:                domain.OrderStatusPending,
		Version:               1,
		ExpiresAt:             now.Add(30 * time.Minute),
		GraceUntil:            now.Add(60 * time.Minute),
		CreatedAt:             now,
		UpdatedAt:             now,
	}
	if err := st.CreateOrder(ctx, o1); err != nil {
		t.Fatalf("create o1: %v", err)
	}

	// Second active order with identical (chain, asset, receive_address, expected_amount) MUST collide.
	o2 := *o1
	o2.ID = "ord_2"
	o2.MerchantOrderID = "M-002"
	o2.IdempotencyKey = "idem-2"
	o2.CheckoutToken = "chk_2"
	if err := st.CreateOrder(ctx, &o2); !errors.Is(err, domain.ErrConflict) {
		t.Fatalf("expected ErrConflict on duplicate active fingerprint, got %v", err)
	}

	// Transactional Outbox: record tx + update order + enqueue webhook atomically.
	err = st.RunInTx(ctx, func(ctx context.Context, tx domain.TxStore) error {
		orderID := o1.ID
		if err := tx.UpsertChainTransaction(ctx, &domain.ChainTransaction{
			ID:            "tx_1",
			TenantID:      "default",
			ProjectID:     "proj_1",
			OrderID:       &orderID,
			MatchStatus:   domain.MatchStatusMatched,
			Chain:         "tron",
			Asset:         "USDT",
			TxHash:        "0xabc",
			LogIndex:      0,
			BlockNumber:   100,
			BlockHash:     "0xblk100",
			FromAddress:   "TFromAddr0000000000000000000000001",
			ToAddress:     o1.ReceiveAddress,
			Amount:        o1.ExpectedAmount,
			Confirmations: 19,
			DetectedAt:    now,
		}); err != nil {
			return err
		}
		if err := o1.Transition(domain.OrderStatusDetected, now); err != nil {
			return err
		}
		if err := o1.Transition(domain.OrderStatusPaid, now); err != nil {
			return err
		}
		o1.PaidAmount = o1.ExpectedAmount
		if err := tx.UpdateOrderWithVersion(ctx, o1); err != nil {
			return err
		}
		return tx.EnqueueWebhook(ctx, &domain.WebhookDelivery{
			ID:          "wh_1",
			TenantID:    "default",
			OrderID:     o1.ID,
			EventType:   "order.paid",
			TargetURL:   "https://merchant.example.com/hook",
			Payload:     `{"event":"order.paid"}`,
			Status:      domain.WebhookStatusPending,
			NextRetryAt: now,
			CreatedAt:   now,
		})
	})
	if err != nil {
		t.Fatalf("outbox tx failed: %v", err)
	}

	// Once o1 is paid (terminal), the partial unique index frees the fingerprint so o2 can now succeed!
	if err := st.CreateOrder(ctx, &o2); err != nil {
		t.Fatalf("expected o2 to succeed after o1 released fingerprint, got %v", err)
	}
}
