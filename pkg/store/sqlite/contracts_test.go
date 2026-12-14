package sqlite

import (
	"context"
	"database/sql"
	"errors"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/shopspring/decimal"

	"github.com/openpaygate/openpaygate/pkg/domain"
)

func openContractsDB(t *testing.T) *Store {
	t.Helper()
	ctx := context.Background()
	st, err := Open(ctx, filepath.Join(t.TempDir(), "contracts.db"))
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	if err := st.Migrate(ctx); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	if _, err := st.WriteDB().ExecContext(ctx, `INSERT OR IGNORE INTO tenants (id, name) VALUES ('t1', 'Tenant 1')`); err != nil {
		t.Fatalf("seed tenant: %v", err)
	}
	return st
}

func TestStore_SharedPoolsAndRawTxProvider(t *testing.T) {
	ctx := context.Background()
	st := openContractsDB(t)

	if st.WriteDB() == nil || st.ReadDB() == nil {
		t.Fatalf("expected non-nil WriteDB and ReadDB")
	}

	now := time.Now().UTC()
	// Verify RunInRawTx shares the same *sql.Tx and rolls back atomically on error.
	sentinel := errors.New("abort tx")
	err := st.RunInRawTx(ctx, func(ctx context.Context, tx domain.TxStore, sqlTx *sql.Tx) error {
		rtp, ok := tx.(RawTxProvider)
		if !ok || rtp.SQLTx() != sqlTx || sqlTx == nil {
			t.Fatalf("expected tx to implement RawTxProvider returning the active *sql.Tx")
		}
		if err := tx.CreateProject(ctx, &domain.Project{
			ID: "proj_rb", TenantID: "t1", Name: "Rollback", APIKey: "pk_rb", APISecretEnc: "enc",
			WebhookEvents: []string{"order.paid"}, OrderTTLSeconds: 1800, GracePeriodSeconds: 1800, CreatedAt: now,
		}); err != nil {
			return err
		}
		return sentinel
	})
	if !errors.Is(err, sentinel) {
		t.Fatalf("expected sentinel error, got %v", err)
	}
	if _, err := st.GetProjectByID(ctx, "t1", "proj_rb"); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("expected rolled-back project to not exist, got %v", err)
	}

	// Verify RunInTx also exposes RawTxProvider and persists WebhookEvents.
	if err := st.RunInTx(ctx, func(ctx context.Context, tx domain.TxStore) error {
		rtp, ok := tx.(RawTxProvider)
		if !ok || rtp.SQLTx() == nil {
			t.Fatalf("expected RunInTx tx to implement RawTxProvider with non-nil *sql.Tx")
		}
		return tx.CreateProject(ctx, &domain.Project{
			ID: "proj_ok", TenantID: "t1", Name: "OK", APIKey: "pk_ok", APISecretEnc: "enc",
			WebhookEvents: []string{"order.paid", "order.overpaid"}, OrderTTLSeconds: 1800, GracePeriodSeconds: 1800, CreatedAt: now,
		})
	}); err != nil {
		t.Fatalf("RunInTx: %v", err)
	}
	p, err := st.GetProjectByID(ctx, "t1", "proj_ok")
	if err != nil {
		t.Fatalf("GetProjectByID: %v", err)
	}
	if !slices.Equal(p.WebhookEvents, []string{"order.paid", "order.overpaid"}) {
		t.Fatalf("unexpected webhook_events: %+v", p.WebhookEvents)
	}
}

func TestStore_DeleteWalletActiveWindowGuardAndProjectFilter(t *testing.T) {
	ctx := context.Background()
	st := openContractsDB(t)
	now := time.Now().UTC()

	for _, pid := range []string{"p1", "p2"} {
		if err := st.CreateProject(ctx, &domain.Project{
			ID: pid, TenantID: "t1", Name: pid, APIKey: "pk_" + pid, APISecretEnc: "enc",
			OrderTTLSeconds: 1800, GracePeriodSeconds: 1800, CreatedAt: now,
		}); err != nil {
			t.Fatalf("create project %s: %v", pid, err)
		}
	}

	addr := "0x1111111111111111111111111111111111111111"
	if err := st.CreateWalletAddress(ctx, &domain.WalletAddress{
		ID: "w1", TenantID: "t1", ProjectID: "p1", Chain: "base", Asset: "USDC",
		Address: addr, Mode: domain.AddressModeFingerprint, IsEnabled: true, CreatedAt: now,
	}); err != nil {
		t.Fatalf("create wallet: %v", err)
	}

	// Create an expired order still inside grace_until referencing w1, plus an order on p2.
	if err := st.CreateOrder(ctx, &domain.Order{
		ID: "ord_grace", TenantID: "t1", ProjectID: "p1", MerchantOrderID: "m1", CheckoutToken: "chk_1",
		FiatCurrency: "USD", FiatAmount: decimal.NewFromInt(10), LockedRate: decimal.NewFromInt(1),
		Chain: "base", Asset: "USDC", ReceiveAddress: addr, ExpectedAmount: decimal.RequireFromString("10.0001"),
		PaidAmount: decimal.Zero, RequiredConfirmations: 1, Status: domain.OrderStatusExpired, Version: 1,
		ExpiresAt: now.Add(-10 * time.Minute), GraceUntil: now.Add(20 * time.Minute), CreatedAt: now, UpdatedAt: now,
	}); err != nil {
		t.Fatalf("create grace order: %v", err)
	}
	if err := st.CreateOrder(ctx, &domain.Order{
		ID: "ord_p2", TenantID: "t1", ProjectID: "p2", MerchantOrderID: "m2", CheckoutToken: "chk_2",
		FiatCurrency: "USD", FiatAmount: decimal.NewFromInt(20), LockedRate: decimal.NewFromInt(1),
		PaidAmount: decimal.Zero, Status: domain.OrderStatusCreated, Version: 1,
		ExpiresAt: now.Add(30 * time.Minute), GraceUntil: now.Add(60 * time.Minute), CreatedAt: now, UpdatedAt: now,
	}); err != nil {
		t.Fatalf("create p2 order: %v", err)
	}

	// Wallet deletion must fail with ErrConflict while grace_until is active.
	if err := st.DeleteWalletAddress(ctx, "t1", "w1"); !errors.Is(err, domain.ErrConflict) {
		t.Fatalf("expected ErrConflict deleting wallet with grace-period order, got %v", err)
	}

	// ProjectID filtering must scope results strictly.
	items, total, err := st.ListOrdersFiltered(ctx, "t1", domain.OrderFilter{ProjectID: "p2"})
	if err != nil || total != 1 || len(items) != 1 || items[0].ID != "ord_p2" {
		t.Fatalf("expected 1 order for p2, got total=%d items=%+v err=%v", total, items, err)
	}

	// Once grace_until has passed, deletion must succeed.
	if _, err := st.WriteDB().ExecContext(ctx, `UPDATE orders SET grace_until = ? WHERE id = ?`, now.Add(-1*time.Minute), "ord_grace"); err != nil {
		t.Fatalf("expire grace_until: %v", err)
	}
	if err := st.DeleteWalletAddress(ctx, "t1", "w1"); err != nil {
		t.Fatalf("expected wallet deletion to succeed after grace window, got %v", err)
	}
}
