package order

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"github.com/shopspring/decimal"

	"github.com/openpaygate/openpaygate/pkg/domain"
	"github.com/openpaygate/openpaygate/pkg/store/sqlite"
)

type recordingRateProvider struct {
	lastTenantID string
}

func (r *recordingRateProvider) GetUSDPerFiat(ctx context.Context, _ string) (decimal.Decimal, error) {
	r.lastTenantID = domain.TenantIDFromContext(ctx)
	return decimal.NewFromInt(1), nil
}

type toggleQuotaGuard struct {
	allow bool
	calls int
}

func (q *toggleQuotaGuard) AllowCreateOrder(_ context.Context, _ string) error {
	q.calls++
	if !q.allow {
		return domain.ErrQuotaExceeded
	}
	return nil
}

func TestOrderService_IdempotencyBeforeQuota_ChainAccess_TenantContext(t *testing.T) {
	ctx := context.Background()
	st, err := sqlite.Open(ctx, filepath.Join(t.TempDir(), "order_contracts.db"))
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	if err := st.Migrate(ctx); err != nil {
		t.Fatalf("migrate: %v", err)
	}

	if _, err := st.WriteDB().ExecContext(ctx, `INSERT OR IGNORE INTO tenants (id, name) VALUES ('tenant_alpha', 'Alpha')`); err != nil {
		t.Fatalf("seed tenant: %v", err)
	}

	now := time.Now().UTC()
	proj := &domain.Project{
		ID: "proj_1", TenantID: "tenant_alpha", Name: "Alpha", APIKey: "pk_alpha", APISecretEnc: "enc",
		OrderTTLSeconds: 1800, GracePeriodSeconds: 1800, CreatedAt: now,
	}
	if err := st.CreateProject(ctx, proj); err != nil {
		t.Fatalf("create project: %v", err)
	}
	if err := st.CreateWalletAddress(ctx, &domain.WalletAddress{
		ID: "w_base", TenantID: "tenant_alpha", ProjectID: proj.ID, Chain: "base", Asset: "USDC",
		Address: "0x1111111111111111111111111111111111111111", Mode: domain.AddressModeFingerprint, IsEnabled: true, CreatedAt: now,
	}); err != nil {
		t.Fatalf("create wallet: %v", err)
	}

	rates := &recordingRateProvider{}
	quota := &toggleQuotaGuard{allow: true}
	svc := NewService(st, rates, NewMemoryLocker(), quota, true)
	svc.SetChainAccessChecker(func(_ context.Context, tenantID, chainID string) error {
		if tenantID == "tenant_alpha" && chainID == "base" {
			return domain.ErrQuotaExceeded
		}
		return nil
	})

	// 1. Create order without chain succeeds, propagates tenantID to RateProvider.
	o1, err := svc.CreateOrder(ctx, CreateOrderInput{
		Project: proj, MerchantOrderID: "M-1", IdempotencyKey: "idem-1",
		FiatCurrency: "USD", FiatAmount: decimal.NewFromInt(25),
	})
	if err != nil {
		t.Fatalf("CreateOrder: %v", err)
	}
	if rates.lastTenantID != "tenant_alpha" {
		t.Fatalf("expected tenant_alpha propagated to RateProvider, got %q", rates.lastTenantID)
	}

	// 2. Exhaust quota: idempotent retry MUST still return o1 without calling QuotaGuard!
	quota.allow = false
	callsBefore := quota.calls
	o1Retry, err := svc.CreateOrder(ctx, CreateOrderInput{
		Project: proj, MerchantOrderID: "M-1", IdempotencyKey: "idem-1",
		FiatCurrency: "USD", FiatAmount: decimal.NewFromInt(25),
	})
	if err != nil || o1Retry.ID != o1.ID {
		t.Fatalf("expected idempotent hit even when quota exhausted, got o=%+v err=%v", o1Retry, err)
	}
	if quota.calls != callsBefore {
		t.Fatalf("expected QuotaGuard not to be invoked on idempotency hit")
	}

	// 3. New order MUST be blocked with ErrQuotaExceeded.
	if _, err := svc.CreateOrder(ctx, CreateOrderInput{
		Project: proj, MerchantOrderID: "M-2", IdempotencyKey: "idem-2",
		FiatCurrency: "USD", FiatAmount: decimal.NewFromInt(25),
	}); !errors.Is(err, domain.ErrQuotaExceeded) {
		t.Fatalf("expected ErrQuotaExceeded, got %v", err)
	}

	// 4. SelectPaymentMethod MUST enforce ChainAccessChecker.
	if _, err := svc.SelectPaymentMethod(ctx, o1.CheckoutToken, "base", "USDC"); !errors.Is(err, domain.ErrQuotaExceeded) {
		t.Fatalf("expected ChainAccessChecker ErrQuotaExceeded on SelectPaymentMethod, got %v", err)
	}
}
