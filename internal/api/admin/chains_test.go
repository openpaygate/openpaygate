package admin

import (
	"bytes"
	"context"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/openpaygate/openpaygate/pkg/chain"
	"github.com/openpaygate/openpaygate/pkg/order"
	"github.com/openpaygate/openpaygate/pkg/rate"
	"github.com/openpaygate/openpaygate/pkg/settlement"
	"github.com/openpaygate/openpaygate/pkg/store/sqlite"
)

type noopQuotaGuard struct{}

func (noopQuotaGuard) AllowCreateOrder(_ context.Context, _ string) error { return nil }

func TestDecodeABIString(t *testing.T) {
	// Standard ABI dynamic string for "USDC"
	// offset = 0x20 (32), len = 4, data = "USDC" padded to 32 bytes
	abiHex := "0x" +
		strings.Repeat("0", 62) + "20" +
		strings.Repeat("0", 62) + "04" +
		hex.EncodeToString([]byte("USDC")) + strings.Repeat("0", 56)
	if got := decodeABIString(abiHex); got != "USDC" {
		t.Fatalf("expected USDC, got %q", got)
	}

	// Fixed bytes32 fallback for "USDT"
	b32Hex := "0x" + hex.EncodeToString([]byte("USDT")) + strings.Repeat("0", 56)
	if got := decodeABIString(b32Hex); got != "USDT" {
		t.Fatalf("expected USDT, got %q", got)
	}
}

func TestProbeSolanaToken(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"jsonrpc": "2.0",
			"id":      1,
			"result": map[string]any{
				"value": map[string]any{
					"data": map[string]any{
						"parsed": map[string]any{
							"type": "mint",
							"info": map[string]any{
								"decimals": 6,
								"extensions": []map[string]any{
									{
										"extension": "tokenMetadata",
										"state":     map[string]string{"symbol": "pyusd"},
									},
								},
							},
						},
					},
				},
			},
		})
	}))
	defer srv.Close()

	// By default, loopback RPC targets must be blocked by SSRF policy.
	if _, _, err := probeSolanaToken(context.Background(), srv.URL, "2b1kV6DkPAnxd5ixfnxCpjxmKwqjjaYmCZfHsFu24GXo"); err == nil {
		t.Fatalf("expected SSRF block on loopback RPC URL when ALLOW_PRIVATE_RPC is unset")
	}

	t.Setenv("ALLOW_PRIVATE_RPC", "true")
	sym, dec, err := probeSolanaToken(context.Background(), srv.URL, "2b1kV6DkPAnxd5ixfnxCpjxmKwqjjaYmCZfHsFu24GXo")
	if err != nil {
		t.Fatalf("probeSolanaToken failed: %v", err)
	}
	if sym != "PYUSD" || dec != 6 {
		t.Fatalf("expected PYUSD / 6 decimals, got %q / %d", sym, dec)
	}
}

func TestAdminChainsTokensAndSettingsFlow(t *testing.T) {
	defer chain.ResetDefaultRegistry()

	ctx := context.Background()
	st, err := sqlite.Open(ctx, filepath.Join(t.TempDir(), "admin_ops.db"))
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	defer st.Close()
	if err := st.Migrate(ctx); err != nil {
		t.Fatalf("migrate: %v", err)
	}

	masterKey := make([]byte, 32)
	rp := rate.NewProvider()
	ordSvc := order.NewService(st, rp, order.NewMemoryLocker(), noopQuotaGuard{}, true)
	settleSvc := settlement.NewService(st, nil)

	h := NewHandler(st, ordSvc, settleSvc, masterKey, "http://localhost:8080", false, true)
	h.SetRateProvider(rp)
	reloadedChains := make(map[string]int)
	h.SetChainReloadHandler(func(cid string) { reloadedChains[cid]++ })
	settingsReloaded := 0
	h.SetSettingsReloadHandler(func() {
		settingsReloaded++
		if rs, err := LoadRuntimeSettings(ctx, st, masterKey); err == nil {
			rp.UpdateOptions(rs.RateMarkupBps, rs.RateFixedOverrides)
		}
	})
	router := h.Routes()

	// 1. Setup first admin & login to get session cookie + CSRF token
	doReq := func(method, path string, body any, cookie *http.Cookie, csrf string) *httptest.ResponseRecorder {
		var rdr *bytes.Reader
		if body != nil {
			b, _ := json.Marshal(body)
			rdr = bytes.NewReader(b)
		} else {
			rdr = bytes.NewReader(nil)
		}
		req := httptest.NewRequest(method, path, rdr)
		req.Header.Set("Content-Type", "application/json")
		if cookie != nil {
			req.AddCookie(cookie)
		}
		if csrf != "" {
			req.Header.Set("X-CSRF-Token", csrf)
		}
		rr := httptest.NewRecorder()
		router.ServeHTTP(rr, req)
		return rr
	}

	if rr := doReq(http.MethodPost, "/setup", map[string]string{"username": "admin", "password": "strongpassword123"}, nil, ""); rr.Code != http.StatusCreated {
		t.Fatalf("setup failed: %d %s", rr.Code, rr.Body.String())
	}
	loginRR := doReq(http.MethodPost, "/login", map[string]string{"username": "admin", "password": "strongpassword123"}, nil, "")
	if loginRR.Code != http.StatusOK {
		t.Fatalf("login failed: %d %s", loginRR.Code, loginRR.Body.String())
	}
	var loginResp struct {
		CSRFToken string `json:"csrf_token"`
	}
	_ = json.Unmarshal(loginRR.Body.Bytes(), &loginResp)
	cookies := loginRR.Result().Cookies()
	if len(cookies) == 0 || loginResp.CSRFToken == "" {
		t.Fatalf("missing session cookie or csrf token")
	}
	sessCookie := cookies[0]
	csrf := loginResp.CSRFToken

	// 2. Create a custom EVM chain (optimism)
	rr := doReq(http.MethodPost, "/chains", map[string]any{
		"chain_id":                "optimism",
		"name":                    "OP Mainnet",
		"evm_chain_id":            10,
		"token_standard":          "ERC-20",
		"rpc_urls":                []string{"https://mainnet.optimism.io"},
		"explorer_tx_base_url":    "https://optimistic.etherscan.io/tx/",
		"explorer_token_base_url": "https://optimistic.etherscan.io/token/",
		"required_confirmations":  20,
		"is_enabled":              true,
	}, sessCookie, csrf)
	if rr.Code != http.StatusCreated {
		t.Fatalf("create chain failed: %d %s", rr.Code, rr.Body.String())
	}
	if reloadedChains["optimism"] != 1 {
		t.Fatalf("expected optimism hot-reload count=1, got %d", reloadedChains["optimism"])
	}

	// 3. Add USDC token to optimism
	rr = doReq(http.MethodPost, "/chains/optimism/tokens", map[string]any{
		"symbol":           "USDC",
		"contract_address": "0x0b2c639c533813f4aa9d7837caf62653d097ff85",
		"decimals":         6,
		"is_enabled":       true,
	}, sessCookie, csrf)
	if rr.Code != http.StatusCreated {
		t.Fatalf("create token failed: %d %s", rr.Code, rr.Body.String())
	}

	cm, tm, err := chain.GetToken("optimism", "USDC")
	if err != nil || cm.ID != "optimism" || tm.Decimals != 6 || !tm.IsEnabled {
		t.Fatalf("expected optimism USDC in live registry, got cm=%+v tm=%+v err=%v", cm, tm, err)
	}

	// 4. Update global FX fixed override & preview rate + scanner intervals
	rr = doReq(http.MethodPatch, "/settings", map[string]any{
		"rate_markup_bps":               100,
		"rate_fixed_overrides":          map[string]string{"CNY": "7.25"},
		"overrides_set":                 true,
		"scanner_interval_seconds":      10,
		"scanner_idle_interval_seconds": 5, // below active -> clamped to 10
	}, sessCookie, csrf)
	if rr.Code != http.StatusOK {
		t.Fatalf("update settings failed: %d %s", rr.Code, rr.Body.String())
	}
	if settingsReloaded != 1 {
		t.Fatalf("expected settingsReloaded=1, got %d", settingsReloaded)
	}
	var settingsResp struct {
		ScannerIntervalSeconds     int `json:"scanner_interval_seconds"`
		ScannerIdleIntervalSeconds int `json:"scanner_idle_interval_seconds"`
	}
	_ = json.Unmarshal(rr.Body.Bytes(), &settingsResp)
	if settingsResp.ScannerIntervalSeconds != 10 || settingsResp.ScannerIdleIntervalSeconds != 10 {
		t.Fatalf("expected scanner intervals 10/10 after clamping, got %+v", settingsResp)
	}

	rr = doReq(http.MethodPost, "/settings/rate-preview", map[string]any{
		"fiat_currency": "CNY",
		"fiat_amount":   "725",
	}, sessCookie, csrf)
	if rr.Code != http.StatusOK {
		t.Fatalf("rate preview failed: %d %s", rr.Code, rr.Body.String())
	}
	var prevResp struct {
		EstimatedUSD string `json:"estimated_usd"`
	}
	_ = json.Unmarshal(rr.Body.Bytes(), &prevResp)
	if prevResp.EstimatedUSD != "100.00" {
		t.Fatalf("expected 725 CNY @ 7.25 = 100.00 USD, got %q", prevResp.EstimatedUSD)
	}
}
