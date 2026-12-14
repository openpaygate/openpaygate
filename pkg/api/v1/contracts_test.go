package v1

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"github.com/openpaygate/openpaygate/pkg/domain"
	"github.com/openpaygate/openpaygate/pkg/order"
	"github.com/openpaygate/openpaygate/pkg/rate"
	"github.com/openpaygate/openpaygate/pkg/security"
	"github.com/openpaygate/openpaygate/pkg/store/sqlite"
)

type noopQuotaGuard struct{}

func (noopQuotaGuard) AllowCreateOrder(_ context.Context, _ string) error { return nil }

func TestV1Handler_CacheInvalidation_TenantStatus_CheckoutURL_ErrorMapping(t *testing.T) {
	ctx := context.Background()
	st, err := sqlite.Open(ctx, filepath.Join(t.TempDir(), "v1_contracts.db"))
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
	masterKey := bytes.Repeat([]byte{0x42}, 32)
	sec1 := "secret-v1"
	sec1Enc, _ := security.EncryptAESGCM(masterKey, []byte(sec1))
	now := time.Now().UTC()
	proj := &domain.Project{
		ID: "p1", TenantID: "t1", Name: "Shop", APIKey: "pk_live_1", APISecretEnc: sec1Enc,
		OrderTTLSeconds: 1800, GracePeriodSeconds: 1800, CreatedAt: now,
	}
	if err := st.CreateProject(ctx, proj); err != nil {
		t.Fatalf("create project: %v", err)
	}

	ordSvc := order.NewService(st, rate.NewProvider(), order.NewMemoryLocker(), noopQuotaGuard{}, true)
	h := NewHandler(st, ordSvc, masterKey, "https://default.example")
	h.SetCheckoutBaseURLResolver(func(_ context.Context, p *domain.Project) string {
		return "https://pay." + p.TenantID + ".example/"
	})
	router := h.Routes()

	signedCreate := func(secret, merchantOrderID string) *httptest.ResponseRecorder {
		body, _ := json.Marshal(map[string]any{
			"merchant_order_id": merchantOrderID,
			"fiat_currency":     "USD",
			"fiat_amount":       "10.00",
		})
		ts := strconv.FormatInt(time.Now().Unix(), 10)
		req := httptest.NewRequest(http.MethodPost, "/orders", bytes.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("X-API-Key", proj.APIKey)
		req.Header.Set("X-Timestamp", ts)
		req.Header.Set("X-Signature", security.SignHMACSHA256([]byte(secret), []byte(ts+".POST./orders."+string(body))))
		rr := httptest.NewRecorder()
		router.ServeHTTP(rr, req)
		return rr
	}

	// 1. Create order with sec1 -> verifies dynamic CheckoutBaseURLResolver.
	rr := signedCreate(sec1, "M-1")
	if rr.Code != http.StatusCreated {
		t.Fatalf("expected 201, got %d %s", rr.Code, rr.Body.String())
	}
	var resp map[string]any
	_ = json.Unmarshal(rr.Body.Bytes(), &resp)
	if got, _ := resp["checkout_url"].(string); !bytes.HasPrefix([]byte(got), []byte("https://pay.t1.example/checkout/")) {
		t.Fatalf("expected custom checkout_url prefix, got %q", got)
	}

	// 2. Rotate secret in DB and invalidate cache -> old secret fails immediately, new secret succeeds.
	sec2 := "secret-v2"
	proj.APISecretEnc, _ = security.EncryptAESGCM(masterKey, []byte(sec2))
	if err := st.UpdateProject(ctx, proj); err != nil {
		t.Fatalf("update project: %v", err)
	}
	h.InvalidateProjectCache(proj.APIKey)
	if rr := signedCreate(sec1, "M-2"); rr.Code != http.StatusUnauthorized {
		t.Fatalf("expected old secret rejected immediately after InvalidateProjectCache, got %d", rr.Code)
	}
	if rr := signedCreate(sec2, "M-2"); rr.Code != http.StatusCreated {
		t.Fatalf("expected new secret accepted after InvalidateProjectCache, got %d %s", rr.Code, rr.Body.String())
	}

	// 3. TenantStatusChecker returning ErrTenantSuspended -> 403 Forbidden.
	h.SetTenantStatusChecker(func(_ context.Context, _ string) error {
		return domain.ErrTenantSuspended
	})
	if rr := signedCreate(sec2, "M-3"); rr.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for suspended tenant, got %d", rr.Code)
	}

	// 4. Domain error mapping checks (409 OptimisticLock, 429 QuotaExceeded, 403 TenantSuspended).
	for _, tc := range []struct {
		err  error
		want int
	}{
		{domain.ErrOptimisticLock, http.StatusConflict},
		{domain.ErrQuotaExceeded, http.StatusTooManyRequests},
		{domain.ErrTenantSuspended, http.StatusForbidden},
	} {
		rec := httptest.NewRecorder()
		handleDomainError(rec, tc.err)
		if rec.Code != tc.want {
			t.Fatalf("handleDomainError(%v): got %d, want %d", tc.err, rec.Code, tc.want)
		}
	}
}
