package api_test

import (
	"bytes"
	"context"
	"crypto/md5"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/shopspring/decimal"

	"github.com/openpaygate/openpaygate/internal/api"
	"github.com/openpaygate/openpaygate/internal/api/admin"
	"github.com/openpaygate/openpaygate/pkg/api/easypay"
	v1 "github.com/openpaygate/openpaygate/pkg/api/v1"
	"github.com/openpaygate/openpaygate/pkg/order"
	"github.com/openpaygate/openpaygate/pkg/security"
	"github.com/openpaygate/openpaygate/pkg/settlement"
	"github.com/openpaygate/openpaygate/pkg/store/sqlite"
)

type noopQuotaGuard struct{}

func (noopQuotaGuard) AllowCreateOrder(_ context.Context, _ string) error { return nil }

type fixedRates struct{}

func (fixedRates) GetUSDPerFiat(_ context.Context, _ string) (decimal.Decimal, error) {
	return decimal.NewFromInt(1), nil
}

func TestHTTPAPI_FullIntegration(t *testing.T) {
	ctx := context.Background()
	st, err := sqlite.Open(ctx, filepath.Join(t.TempDir(), "api_int.db"))
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	defer func() { _ = st.Close() }()
	if err := st.Migrate(ctx); err != nil {
		t.Fatalf("migrate: %v", err)
	}

	masterKey := bytes.Repeat([]byte{0x42}, 32)
	orderSvc := order.NewService(st, fixedRates{}, order.NewMemoryLocker(), noopQuotaGuard{}, false)
	settleSvc := settlement.NewService(st, nil)

	router := api.NewRouter(api.RouterDeps{
		Store:     st,
		V1Handler: v1.NewHandler(st, orderSvc, masterKey, "https://pay.test"),
		EasyPay:   easypay.NewHandler(st, orderSvc, masterKey, "https://pay.test"),
		Admin:     admin.NewHandler(st, orderSvc, settleSvc, masterKey, "https://pay.test", false, false),
	})

	ts := httptest.NewServer(router)
	defer ts.Close()

	// 1. Healthz, Metrics & Robots anti-indexing guard
	resp, err := http.Get(ts.URL + "/healthz")
	if err != nil || resp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 /healthz, got %v %v", resp, err)
	}
	if got := resp.Header.Get("X-Robots-Tag"); !strings.Contains(got, "noindex") {
		t.Fatalf("expected X-Robots-Tag noindex header, got %q", got)
	}
	resp.Body.Close()

	robotsResp, err := http.Get(ts.URL + "/robots.txt")
	if err != nil || robotsResp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 /robots.txt, got %v %v", robotsResp, err)
	}
	var robotsBuf bytes.Buffer
	_, _ = robotsBuf.ReadFrom(robotsResp.Body)
	robotsResp.Body.Close()
	if !strings.Contains(robotsBuf.String(), "Disallow: /") {
		t.Fatalf("expected Disallow: / in /robots.txt, got %q", robotsBuf.String())
	}

	resp, err = http.Get(ts.URL + "/metrics")
	if err != nil || resp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 /metrics, got %v %v", resp, err)
	}
	resp.Body.Close()

	// 2. Admin first-time setup & login
	postJSON(t, ts.URL+"/admin/api/setup", map[string]any{
		"username": "admin",
		"password": "SuperStrongPassword123!",
	}, nil, http.StatusCreated)

	loginResp := postJSON(t, ts.URL+"/admin/api/login", map[string]any{
		"username": "admin",
		"password": "SuperStrongPassword123!",
	}, nil, http.StatusOK)
	var loginData struct {
		CSRFToken string `json:"csrf_token"`
	}
	_ = json.NewDecoder(loginResp.Body).Decode(&loginData)
	loginResp.Body.Close()
	cookies := loginResp.Cookies()
	if len(cookies) == 0 || loginData.CSRFToken == "" {
		t.Fatalf("expected session cookie and csrf_token")
	}

	// 3. CSRF guard must reject POST without X-CSRF-Token
	reqNoCSRF, _ := http.NewRequest(http.MethodPost, ts.URL+"/admin/api/projects", strings.NewReader(`{"name":"Fail"}`))
	for _, c := range cookies {
		reqNoCSRF.AddCookie(c)
	}
	noCSRFResp, _ := http.DefaultClient.Do(reqNoCSRF)
	noCSRFResp.Body.Close()
	if noCSRFResp.StatusCode != http.StatusForbidden {
		t.Fatalf("expected 403 without CSRF token, got %d", noCSRFResp.StatusCode)
	}

	// 4. Create Project with EasyPay enabled
	authHeaders := map[string]string{"X-CSRF-Token": loginData.CSRFToken}
	projResp := postJSONWithCookies(t, ts.URL+"/admin/api/projects", map[string]any{
		"name":            "Shop A",
		"webhook_url":     "https://merchant.example.com/hook",
		"easypay_enabled": true,
	}, authHeaders, cookies, http.StatusCreated)
	var projData struct {
		ProjectID     string `json:"project_id"`
		APIKey        string `json:"api_key"`
		APISecret     string `json:"api_secret"`
		EasyPaySecret string `json:"easypay_secret"`
	}
	_ = json.NewDecoder(projResp.Body).Decode(&projData)
	projResp.Body.Close()

	// 5. Add BSC USDT & Base USDC watch-only wallets
	w1 := postJSONWithCookies(t, ts.URL+"/admin/api/projects/"+projData.ProjectID+"/wallets", map[string]any{
		"chain":   "bsc",
		"asset":   "USDT",
		"address": "0x1111111111111111111111111111111111111111",
	}, authHeaders, cookies, http.StatusCreated)
	w1.Body.Close()

	w2 := postJSONWithCookies(t, ts.URL+"/admin/api/projects/"+projData.ProjectID+"/wallets", map[string]any{
		"chain":   "base",
		"asset":   "USDC",
		"address": "0x2222222222222222222222222222222222222222",
	}, authHeaders, cookies, http.StatusCreated)
	w2.Body.Close()

	// 6. Merchant HMAC POST /v1/orders + Idempotency check
	orderBody := `{"merchant_order_id":"M-100","fiat_currency":"USD","fiat_amount":"25.00","chain":"bsc","asset":"USDT"}`
	ord1 := signedV1Post(t, ts.URL, "/v1/orders", projData.APIKey, projData.APISecret, "idem-100", orderBody, http.StatusCreated)
	ord2 := signedV1Post(t, ts.URL, "/v1/orders", projData.APIKey, projData.APISecret, "idem-100", orderBody, http.StatusCreated)
	if ord1["order_id"] != ord2["order_id"] {
		t.Fatalf("idempotency failed: %v != %v", ord1["order_id"], ord2["order_id"])
	}

	// 7. Checkout state & switch chain (bsc/USDT -> base/USDC)
	token := ord1["checkout_token"].(string)
	selResp := postJSON(t, ts.URL+"/v1/checkout/"+token+"/select", map[string]any{
		"chain": "base",
		"asset": "USDC",
	}, nil, http.StatusOK)
	var selState map[string]any
	_ = json.NewDecoder(selResp.Body).Decode(&selState)
	selResp.Body.Close()
	if selState["chain"] != "base" || selState["asset"] != "USDC" {
		t.Fatalf("expected switched chain base/USDC, got %v/%v", selState["chain"], selState["asset"])
	}
	if selState["project_name"] != "Shop A" {
		t.Fatalf("expected project_name Shop A, got %v", selState["project_name"])
	}
	chans, ok := selState["available_channels"].([]any)
	if !ok || len(chans) != 2 {
		t.Fatalf("expected 2 dynamic available_channels (bsc/USDT, base/USDC), got %v", selState["available_channels"])
	}

	// 8. EasyPay mapi.php valid request & SSRF rejection
	epParams := url.Values{
		"pid":          {projData.APIKey},
		"out_trade_no": {"EP-001"},
		"money":        {"15.00"},
		"currency":     {"USD"},
		"type":         {"usdc_base"},
		"notify_url":   {"https://merchant.example.com/ep-notify"},
	}
	epParams.Set("sign", signEasyPay(epParams, projData.EasyPaySecret))
	epResp, err := http.Get(ts.URL + "/easypay/mapi.php?" + epParams.Encode())
	if err != nil || epResp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 easypay mapi, got %v %v", epResp, err)
	}
	epResp.Body.Close()

	// SSRF notify_url must be blocked
	epBad := url.Values{
		"pid":          {projData.APIKey},
		"out_trade_no": {"EP-SSRF"},
		"money":        {"15.00"},
		"currency":     {"USD"},
		"notify_url":   {"http://127.0.0.1:8080/internal"},
	}
	epBad.Set("sign", signEasyPay(epBad, projData.EasyPaySecret))
	epBadResp, _ := http.Get(ts.URL + "/easypay/mapi.php?" + epBad.Encode())
	epBadResp.Body.Close()
	if epBadResp.StatusCode != http.StatusBadRequest {
		t.Fatalf("expected 400 for SSRF notify_url, got %d", epBadResp.StatusCode)
	}

	// 9. Admin CSV export
	csvReq, _ := http.NewRequest(http.MethodGet, ts.URL+"/admin/api/orders/export.csv", nil)
	for _, c := range cookies {
		csvReq.AddCookie(c)
	}
	csvResp, err := http.DefaultClient.Do(csvReq)
	if err != nil || csvResp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 CSV export, got %v %v", csvResp, err)
	}
	csvResp.Body.Close()
}

func postJSON(t *testing.T, url string, body any, headers map[string]string, wantStatus int) *http.Response {
	return postJSONWithCookies(t, url, body, headers, nil, wantStatus)
}

func postJSONWithCookies(t *testing.T, url string, body any, headers map[string]string, cookies []*http.Cookie, wantStatus int) *http.Response {
	t.Helper()
	raw, _ := json.Marshal(body)
	req, _ := http.NewRequest(http.MethodPost, url, bytes.NewReader(raw))
	req.Header.Set("Content-Type", "application/json")
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	for _, c := range cookies {
		req.AddCookie(c)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("POST %s failed: %v", url, err)
	}
	if resp.StatusCode != wantStatus {
		t.Fatalf("POST %s status=%d want=%d", url, resp.StatusCode, wantStatus)
	}
	return resp
}

func signedV1Post(t *testing.T, baseURL, path, apiKey, apiSecret, idempKey, rawBody string, wantStatus int) map[string]any {
	t.Helper()
	ts := strconv.FormatInt(time.Now().Unix(), 10)
	sig := security.SignHMACSHA256([]byte(apiSecret), []byte(ts+".POST."+path+"."+rawBody))
	req, _ := http.NewRequest(http.MethodPost, baseURL+path, strings.NewReader(rawBody))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-API-Key", apiKey)
	req.Header.Set("X-Timestamp", ts)
	req.Header.Set("X-Signature", sig)
	req.Header.Set("Idempotency-Key", idempKey)

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("signed POST %s failed: %v", path, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != wantStatus {
		t.Fatalf("signed POST %s status=%d want=%d", path, resp.StatusCode, wantStatus)
	}
	var out map[string]any
	_ = json.NewDecoder(resp.Body).Decode(&out)
	return out
}

func signEasyPay(values url.Values, secret string) string {
	keys := make([]string, 0, len(values))
	for k := range values {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	var sb strings.Builder
	for i, k := range keys {
		if i > 0 {
			sb.WriteByte('&')
		}
		sb.WriteString(k + "=" + values.Get(k))
	}
	sb.WriteString(secret)
	sum := md5.Sum([]byte(sb.String()))
	return hex.EncodeToString(sum[:])
}
