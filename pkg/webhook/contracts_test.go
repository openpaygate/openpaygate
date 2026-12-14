package webhook

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/shopspring/decimal"

	"github.com/openpaygate/openpaygate/pkg/domain"
	"github.com/openpaygate/openpaygate/pkg/store/sqlite"
)

func TestDispatcher_PerTenantConcurrencyAndDeliveryPolicy(t *testing.T) {
	ctx := context.Background()
	st, err := sqlite.Open(ctx, filepath.Join(t.TempDir(), "wh_contracts.db"))
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	if err := st.Migrate(ctx); err != nil {
		t.Fatalf("migrate: %v", err)
	}

	var inFlightT1 atomic.Int32
	var maxInFlightT1 atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		cur := inFlightT1.Add(1)
		for {
			prev := maxInFlightT1.Load()
			if cur <= prev || maxInFlightT1.CompareAndSwap(prev, cur) {
				break
			}
		}
		time.Sleep(25 * time.Millisecond)
		inFlightT1.Add(-1)
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	now := time.Now().UTC()
	for _, tid := range []string{"t1", "t2"} {
		if _, err := st.WriteDB().ExecContext(ctx, `INSERT OR IGNORE INTO tenants (id, name) VALUES (?, ?)`, tid, tid); err != nil {
			t.Fatalf("seed tenant %s: %v", tid, err)
		}
		if err := st.CreateProject(ctx, &domain.Project{
			ID: "p_" + tid, TenantID: tid, Name: tid, APIKey: "pk_" + tid, APISecretEnc: "enc",
			WebhookURL: srv.URL, OrderTTLSeconds: 1800, GracePeriodSeconds: 1800, CreatedAt: now,
		}); err != nil {
			t.Fatalf("create project: %v", err)
		}
		if err := st.CreateOrder(ctx, &domain.Order{
			ID: "ord_" + tid, TenantID: tid, ProjectID: "p_" + tid, MerchantOrderID: "m_" + tid, CheckoutToken: "chk_" + tid,
			FiatCurrency: "USD", FiatAmount: decimal.NewFromInt(10), LockedRate: decimal.NewFromInt(1),
			PaidAmount: decimal.NewFromInt(10), Status: domain.OrderStatusPaid, Version: 1,
			ExpiresAt: now.Add(30 * time.Minute), GraceUntil: now.Add(60 * time.Minute), CreatedAt: now, UpdatedAt: now,
		}); err != nil {
			t.Fatalf("create order: %v", err)
		}
	}

	// Enqueue 3 webhooks for t1 (capped to concurrency 1) and 1 for t2 (deferred by policy).
	for i := 0; i < 3; i++ {
		if err := st.EnqueueWebhook(ctx, &domain.WebhookDelivery{
			ID: "wh_t1_" + string(rune('a'+i)), TenantID: "t1", OrderID: "ord_t1", EventType: "order.paid",
			TargetURL: srv.URL, Payload: `{"event":"order.paid"}`, Status: domain.WebhookStatusPending,
			NextRetryAt: now.Add(-time.Second), CreatedAt: now,
		}); err != nil {
			t.Fatalf("enqueue t1: %v", err)
		}
	}
	if err := st.EnqueueWebhook(ctx, &domain.WebhookDelivery{
		ID: "wh_t2_defer", TenantID: "t2", OrderID: "ord_t2", EventType: "order.paid",
		TargetURL: srv.URL, Payload: `{"event":"order.paid"}`, Status: domain.WebhookStatusPending,
		NextRetryAt: now.Add(-time.Second), CreatedAt: now,
	}); err != nil {
		t.Fatalf("enqueue t2: %v", err)
	}

	d := NewDispatcher(st, bytes.Repeat([]byte{0x11}, 32), true,
		WithPerTenantConcurrency(1),
		WithDeliveryPolicy(func(_ context.Context, item *domain.WebhookDelivery) (bool, time.Duration, string) {
			if item.TenantID == "t2" {
				return false, 30 * time.Second, "tenant paused"
			}
			return true, 0, ""
		}),
	)
	d.client = srv.Client()
	d.skipURLValidation = true

	if n := d.processBatch(ctx); n != 4 {
		t.Fatalf("expected 4 claimed webhooks, got %d", n)
	}
	if maxInFlightT1.Load() > 1 {
		t.Fatalf("expected per-tenant concurrency <= 1 for t1, got %d", maxInFlightT1.Load())
	}
	t2Item, err := st.GetWebhookDeliveryByID(ctx, "wh_t2_defer")
	if err != nil {
		t.Fatalf("get wh_t2_defer: %v", err)
	}
	if t2Item.Status != domain.WebhookStatusPending || t2Item.AttemptCount != 0 || t2Item.LastError != "tenant paused" {
		t.Fatalf("expected t2 webhook deferred without consuming attempt, got %+v", t2Item)
	}
}
