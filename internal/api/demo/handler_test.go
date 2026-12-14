package demo_test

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

	"github.com/openpaygate/openpaygate/internal/api"
	"github.com/openpaygate/openpaygate/internal/api/admin"
	"github.com/openpaygate/openpaygate/internal/api/demo"
	"github.com/openpaygate/openpaygate/pkg/order"
	"github.com/openpaygate/openpaygate/pkg/rate"
	"github.com/openpaygate/openpaygate/pkg/security"
	"github.com/openpaygate/openpaygate/pkg/settlement"
	"github.com/openpaygate/openpaygate/pkg/store/sqlite"
)

type noopQuotaGuard struct{}

func (noopQuotaGuard) AllowCreateOrder(_ context.Context, _ string) error { return nil }

func setupDemoTest(t *testing.T) (http.Handler, *demo.Handler, *sqlite.Store, []byte) {
	t.Helper()
	ctx := context.Background()
	dbPath := filepath.Join(t.TempDir(), "demo.db")
	st, err := sqlite.Open(ctx, dbPath)
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	if err := st.Migrate(ctx); err != nil {
		t.Fatalf("migrate: %v", err)
	}

	masterKey := bytes.Repeat([]byte{0x42}, 32)
	if err := demo.SeedDemoData(ctx, st, masterKey, "https://demo.example.com"); err != nil {
		t.Fatalf("seed demo data: %v", err)
	}
	// Verify idempotency
	if err := demo.SeedDemoData(ctx, st, masterKey, "https://demo.example.com"); err != nil {
		t.Fatalf("seed demo data (2nd call): %v", err)
	}

	rateProv := rate.NewProvider()
	orderSvc := order.NewService(st, rateProv, order.NewMemoryLocker(), noopQuotaGuard{}, true)
	settleSvc := settlement.NewService(st, nil)
	adminHandler := admin.NewHandler(st, orderSvc, settleSvc, masterKey, "https://demo.example.com", false, true)
	demoHandler := demo.NewHandler(demo.Options{
		Store:                  st,
		Orders:                 orderSvc,
		MasterKey:              masterKey,
		AppBaseURL:             "https://demo.example.com",
		DBDriver:               "sqlite",
		FaucetURL:              "http://127.0.0.1:18546",
		ResetHours:             6,
		RateLimitRPM:           10,
		CookieSecure:           false,
		WebhookReceiverEnabled: true,
	})

	router := api.NewRouter(api.RouterDeps{
		Store:            st,
		Admin:            adminHandler,
		Demo:             demoHandler,
		DemoMode:         true,
		DemoRateLimitRPM: 10,
	})
	return router, demoHandler, st, masterKey
}

func TestDemoRuntimeAndReadOnlyIsolation(t *testing.T) {
	router, _, _, _ := setupDemoTest(t)

	// 1. GET /api/demo/runtime
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/demo/runtime", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 for runtime, got %d: %s", rec.Code, rec.Body.String())
	}
	var rt map[string]any
	_ = json.Unmarshal(rec.Body.Bytes(), &rt)
	if rt["demo_mode"] != true {
		t.Fatalf("expected demo_mode=true, got %v", rt["demo_mode"])
	}

	// 2. POST /api/demo/admin-login
	loginRec := httptest.NewRecorder()
	router.ServeHTTP(loginRec, httptest.NewRequest(http.MethodPost, "/api/demo/admin-login", nil))
	if loginRec.Code != http.StatusOK {
		t.Fatalf("expected 200 for admin-login, got %d: %s", loginRec.Code, loginRec.Body.String())
	}
	cookies := loginRec.Result().Cookies()
	if len(cookies) == 0 {
		t.Fatalf("expected session cookie from admin-login")
	}
	var loginBody map[string]any
	_ = json.Unmarshal(loginRec.Body.Bytes(), &loginBody)
	csrf, _ := loginBody["csrf_token"].(string)

	// 3. GET /admin/api/projects allowed
	getReq := httptest.NewRequest(http.MethodGet, "/admin/api/projects", nil)
	getReq.AddCookie(cookies[0])
	getRec := httptest.NewRecorder()
	router.ServeHTTP(getRec, getReq)
	if getRec.Code != http.StatusOK {
		t.Fatalf("expected 200 for GET /admin/api/projects, got %d: %s", getRec.Code, getRec.Body.String())
	}

	// 4. POST /admin/api/projects blocked with 403 DEMO_READ_ONLY
	postReq := httptest.NewRequest(http.MethodPost, "/admin/api/projects", bytes.NewBufferString(`{"name":"hack"}`))
	postReq.AddCookie(cookies[0])
	postReq.Header.Set(admin.CSRFHeaderName, csrf)
	postRec := httptest.NewRecorder()
	router.ServeHTTP(postRec, postReq)
	if postRec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for POST /admin/api/projects, got %d", postRec.Code)
	}
	var errBody map[string]string
	_ = json.Unmarshal(postRec.Body.Bytes(), &errBody)
	if errBody["code"] != "DEMO_READ_ONLY" {
		t.Fatalf("expected code=DEMO_READ_ONLY, got %q", errBody["code"])
	}

	// 5. POST /admin/api/transactions/tx_missing/bind is NOT blocked by DemoReadOnlyMiddleware (reaches handler -> 400/404)
	bindReq := httptest.NewRequest(http.MethodPost, "/admin/api/transactions/tx_missing/bind", bytes.NewBufferString(`{"order_id":"ord_1"}`))
	bindReq.AddCookie(cookies[0])
	bindReq.Header.Set(admin.CSRFHeaderName, csrf)
	bindRec := httptest.NewRecorder()
	router.ServeHTTP(bindRec, bindReq)
	if bindRec.Code == http.StatusForbidden {
		t.Fatalf("expected orphan bind to bypass DEMO_READ_ONLY, got 403: %s", bindRec.Body.String())
	}
}

func TestDemoMockWebhookVerification(t *testing.T) {
	router, demoHandler, st, masterKey := setupDemoTest(t)

	proj, err := st.GetProjectByID(context.Background(), demo.DemoTenantID, demo.DemoProjectID)
	if err != nil {
		t.Fatalf("get demo project: %v", err)
	}
	whSecret, err := security.DecryptAESGCM(masterKey, proj.WebhookSecretEnc)
	if err != nil {
		t.Fatalf("decrypt webhook secret: %v", err)
	}

	payload := `{"event":"order.paid","order_id":"ord_demo_123"}`
	ts := strconv.FormatInt(time.Now().Unix(), 10)
	sig := security.SignHMACSHA256(whSecret, []byte(ts+"."+payload))

	req := httptest.NewRequest(http.MethodPost, demoHandler.MockWebhookURL(), bytes.NewBufferString(payload))
	req.Header.Set("X-Webhook-Id", "wh_1")
	req.Header.Set("X-Webhook-Timestamp", ts)
	req.Header.Set("X-Webhook-Signature", sig)

	status, _ := demoHandler.HandleInternalWebhook(req)
	if status != http.StatusOK {
		t.Fatalf("expected 200 from HandleInternalWebhook, got %d", status)
	}

	// Query captured events
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/demo/webhook-events/ord_demo_123", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 for webhook-events, got %d", rec.Code)
	}
	var out struct {
		Events []demo.WebhookEventRecord `json:"events"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatalf("decode events: %v", err)
	}
	if len(out.Events) != 1 || !out.Events[0].Verified || out.Events[0].Protocol != "hmac_sha256" {
		t.Fatalf("unexpected webhook events: %+v", out.Events)
	}
}
