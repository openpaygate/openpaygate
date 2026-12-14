package demo

import (
	"bytes"
	"context"
	"crypto/subtle"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/url"
	"runtime/metrics"
	"strings"
	"sync"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/shopspring/decimal"
	"golang.org/x/crypto/bcrypt"

	"github.com/openpaygate/openpaygate/internal/api/admin"
	"github.com/openpaygate/openpaygate/pkg/domain"
	"github.com/openpaygate/openpaygate/pkg/order"
	"github.com/openpaygate/openpaygate/pkg/security"
)

const (
	DemoTenantID     = "default"
	DemoAdminUser    = "demo-admin"
	DemoProjectID    = "proj_demo_live"
	DemoWalletBase   = "0x70997970C51812dc3A010C7d01b50e0d17dc79C8" // Anvil Account #1 (distinct from faucet sender #0)
	maxWebhookEvents = 50
)

type WebhookEventRecord struct {
	ID         string            `json:"id"`
	OrderID    string            `json:"order_id"`
	EventType  string            `json:"event_type"`
	Protocol   string            `json:"protocol"` // "hmac_sha256" | "easypay_md5"
	Verified   bool              `json:"verified"`
	Signature  string            `json:"signature"`
	Timestamp  string            `json:"timestamp"`
	Headers    map[string]string `json:"headers,omitempty"`
	Payload    string            `json:"payload"`
	ReceivedAt time.Time         `json:"received_at"`
}

type Options struct {
	Store                   domain.Store
	Orders                  *order.Service
	MasterKey               []byte
	AppBaseURL              string
	DBDriver                string
	FaucetURL               string
	ResetHours              int
	RateLimitRPM            int
	CookieSecure            bool
	WebhookReceiverEnabled  bool
	DemoActionRateLimitFunc func(http.Handler) http.Handler
}

type Handler struct {
	opts       Options
	httpClient *http.Client
	startedAt  time.Time

	reorgMu          sync.Mutex
	hasReorgSnapshot bool
	reorgSnapshotAt  time.Time
	webhookMu        sync.RWMutex
	events           []WebhookEventRecord
}

func NewHandler(opts Options) *Handler {
	if opts.ResetHours <= 0 {
		opts.ResetHours = 6
	}
	if opts.FaucetURL == "" {
		opts.FaucetURL = "http://faucet:8546"
	}
	opts.FaucetURL = strings.TrimRight(opts.FaucetURL, "/")
	opts.AppBaseURL = strings.TrimRight(opts.AppBaseURL, "/")
	return &Handler{
		opts:       opts,
		httpClient: &http.Client{Timeout: 15 * time.Second},
		startedAt:  time.Now().UTC(),
		events:     make([]WebhookEventRecord, 0, maxWebhookEvents),
	}
}

// SeedDemoData idempotently provisions a demo admin, demo project (with EasyPay enabled),
// and watch-only Anvil wallets so every cold reset boots directly into a ready-to-use sandbox.
func SeedDemoData(ctx context.Context, st domain.Store, masterKey []byte, appBaseURL string) error {
	now := time.Now().UTC()

	// 1. Ensure demo admin user exists
	if cnt, err := st.CountAdminUsers(ctx); err != nil {
		return fmt.Errorf("count admin users: %w", err)
	} else if cnt == 0 {
		randPass, err := security.RandomHex(20)
		if err != nil {
			return err
		}
		hash, err := bcrypt.GenerateFromPassword([]byte(randPass), bcrypt.DefaultCost)
		if err != nil {
			return err
		}
		uid, err := security.RandomHex(8)
		if err != nil {
			return err
		}
		if err := st.CreateAdminUser(ctx, &domain.AdminUser{
			ID:                 "adm_" + uid,
			Username:           DemoAdminUser,
			PasswordHash:       string(hash),
			MustChangePassword: false,
			CreatedAt:          now,
			UpdatedAt:          now,
		}); err != nil {
			return fmt.Errorf("create demo admin: %w", err)
		}
	}

	// 2. Ensure demo merchant project exists
	mockWebhookURL := strings.TrimRight(appBaseURL, "/") + "/api/demo/mock-webhook"
	proj, err := st.GetProjectByID(ctx, DemoTenantID, DemoProjectID)
	if err != nil {
		apiKey, _ := security.RandomHex(12)
		apiSecret, _ := security.RandomHex(24)
		whSecret, _ := security.RandomHex(24)
		epSecret, _ := security.RandomHex(16)

		apiSecretEnc, err := security.EncryptAESGCM(masterKey, []byte(apiSecret))
		if err != nil {
			return err
		}
		whSecretEnc, err := security.EncryptAESGCM(masterKey, []byte(whSecret))
		if err != nil {
			return err
		}
		epSecretEnc, err := security.EncryptAESGCM(masterKey, []byte(epSecret))
		if err != nil {
			return err
		}

		proj = &domain.Project{
			ID:                 DemoProjectID,
			TenantID:           DemoTenantID,
			Name:               "OpenPayGate Live Demo Store",
			APIKey:             "opg_demo_" + apiKey,
			APISecretEnc:       apiSecretEnc,
			WebhookURL:         mockWebhookURL,
			WebhookSecretEnc:   whSecretEnc,
			EasyPayEnabled:     true,
			EasyPaySecretEnc:   epSecretEnc,
			UnderpaidTolBps:    0,
			OrderTTLSeconds:    1800,
			GracePeriodSeconds: 3600,
			CreatedAt:          now,
		}
		if err := st.CreateProject(ctx, proj); err != nil {
			return fmt.Errorf("create demo project: %w", err)
		}
	}

	// 3. Ensure Anvil watch-only wallets exist (Base USDC always; BSC USDT if BSC is enabled)
	wallets, err := st.ListWallets(ctx, DemoTenantID)
	if err != nil {
		return fmt.Errorf("list demo wallets: %w", err)
	}
	hasWallet := func(chainID, asset string) bool {
		for _, w := range wallets {
			if w.ProjectID == proj.ID && w.Chain == chainID && w.Asset == asset && w.IsEnabled {
				return true
			}
		}
		return false
	}

	if !hasWallet("base", "USDC") {
		wid, _ := security.RandomHex(8)
		if err := st.CreateWalletAddress(ctx, &domain.WalletAddress{
			ID:        "wal_" + wid,
			TenantID:  DemoTenantID,
			ProjectID: proj.ID,
			Chain:     "base",
			Asset:     "USDC",
			Address:   DemoWalletBase,
			Mode:      domain.AddressModeFingerprint,
			IsEnabled: true,
			CreatedAt: now,
		}); err != nil {
			return fmt.Errorf("create base demo wallet: %w", err)
		}
	}

	if bscCfg, err := st.GetChainConfig(ctx, "bsc"); err == nil && bscCfg != nil && bscCfg.IsEnabled && !hasWallet("bsc", "USDT") {
		wid, _ := security.RandomHex(8)
		_ = st.CreateWalletAddress(ctx, &domain.WalletAddress{
			ID:        "wal_" + wid,
			TenantID:  DemoTenantID,
			ProjectID: proj.ID,
			Chain:     "bsc",
			Asset:     "USDT",
			Address:   DemoWalletBase,
			Mode:      domain.AddressModeFingerprint,
			IsEnabled: true,
			CreatedAt: now,
		})
	}

	return nil
}

func (h *Handler) MockWebhookURL() string {
	return h.opts.AppBaseURL + "/api/demo/mock-webhook"
}

func (h *Handler) Routes() chi.Router {
	r := chi.NewRouter()

	r.Get("/runtime", h.handleRuntime)
	r.Get("/webhook-events/{order_id}", h.handleGetWebhookEvents)

	if h.opts.WebhookReceiverEnabled {
		r.Post("/mock-webhook", h.handleMockWebhookHTTP)
		r.Get("/mock-webhook", h.handleMockWebhookHTTP)
	}

	// Rate-limited sandbox mutation endpoints (includes demo admin-login to prevent session table flooding).
	r.Group(func(r chi.Router) {
		if h.opts.DemoActionRateLimitFunc != nil {
			r.Use(h.opts.DemoActionRateLimitFunc)
		}
		r.Post("/admin-login", h.handleDemoAdminLogin)
		r.Post("/orders", h.handleCreateDemoOrder)
		r.Post("/easypay-url", h.handleCreateEasyPayURL)
		r.Post("/pay", h.handleDemoPay)
		r.Post("/mine", h.handleDemoMine)
		r.Post("/reorg", h.handleDemoReorg)
	})

	return r
}

func (h *Handler) handleRuntime(w http.ResponseWriter, r *http.Request) {
	// Lock-free runtime/metrics instead of runtime.ReadMemStats (eliminates STW GC pause).
	samples := []metrics.Sample{{Name: "/memory/classes/heap/objects:bytes"}}
	metrics.Read(samples)
	var ramMiB float64
	if samples[0].Value.Kind() == metrics.KindUint64 {
		ramMiB = math.Round(float64(samples[0].Value.Uint64())/(1024*1024)*10) / 10
	}

	h.reorgMu.Lock()
	if h.hasReorgSnapshot && time.Since(h.reorgSnapshotAt) > 10*time.Minute {
		h.hasReorgSnapshot = false
		h.reorgSnapshotAt = time.Time{}
	}
	canReorg := h.hasReorgSnapshot
	h.reorgMu.Unlock()

	nextReset := nextResetBoundary(time.Now().UTC(), h.opts.ResetHours)
	writeJSON(w, http.StatusOK, map[string]any{
		"demo_mode":                true,
		"ram_mib":                  ramMiB,
		"db_driver":                h.opts.DBDriver,
		"chain_id":                 8453,
		"reset_hours":              h.opts.ResetHours,
		"next_reset_at":            nextReset.Format(time.RFC3339),
		"webhook_receiver_enabled": h.opts.WebhookReceiverEnabled,
		"can_reorg":                canReorg,
	})
}

func nextResetBoundary(now time.Time, intervalHours int) time.Time {
	if intervalHours <= 0 {
		intervalHours = 6
	}
	dayStart := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC)
	elapsedHours := int(now.Sub(dayStart) / time.Hour)
	nextSlot := ((elapsedHours / intervalHours) + 1) * intervalHours
	return dayStart.Add(time.Duration(nextSlot) * time.Hour)
}

func (h *Handler) handleDemoAdminLogin(w http.ResponseWriter, r *http.Request) {
	user, err := h.opts.Store.GetAdminUserByUsername(r.Context(), DemoAdminUser)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "demo admin not initialized")
		return
	}
	sessID, err := security.RandomHex(24)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "session error")
		return
	}
	csrfToken, err := security.RandomHex(24)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "csrf error")
		return
	}
	now := time.Now().UTC()
	exp := now.Add(6 * time.Hour)
	if err := h.opts.Store.CreateAdminSession(r.Context(), &domain.AdminSession{
		ID:        sessID,
		UserID:    user.ID,
		CSRFToken: csrfToken,
		ExpiresAt: exp,
		CreatedAt: now,
	}); err != nil {
		writeErr(w, http.StatusInternalServerError, "failed to create demo session")
		return
	}

	admin.SetSessionCookie(w, sessID, exp, h.opts.CookieSecure)
	writeJSON(w, http.StatusOK, map[string]any{
		"username":   user.Username,
		"csrf_token": csrfToken,
		"demo_mode":  true,
		"read_only":  true,
	})
}

func (h *Handler) handleCreateDemoOrder(w http.ResponseWriter, r *http.Request) {
	var req struct {
		FiatCurrency string `json:"fiat_currency"`
		FiatAmount   string `json:"fiat_amount"`
		Chain        string `json:"chain"`
		Asset        string `json:"asset"`
	}
	if r.Body != nil {
		_ = json.NewDecoder(io.LimitReader(r.Body, 1<<16)).Decode(&req)
	}
	fiatCurrency := strings.ToUpper(strings.TrimSpace(req.FiatCurrency))
	if fiatCurrency == "" {
		fiatCurrency = "USD"
	}
	fiatAmt := decimal.NewFromFloat(19.90)
	if strings.TrimSpace(req.FiatAmount) != "" {
		if parsed, err := decimal.NewFromString(strings.TrimSpace(req.FiatAmount)); err == nil && parsed.GreaterThan(decimal.Zero) && parsed.LessThanOrEqual(decimal.NewFromInt(10000)) {
			fiatAmt = parsed
		}
	}
	chainID := strings.ToLower(strings.TrimSpace(req.Chain))
	if chainID == "" {
		chainID = "base"
	}
	asset := strings.ToUpper(strings.TrimSpace(req.Asset))
	if asset == "" {
		if chainID == "bsc" {
			asset = "USDT"
		} else {
			asset = "USDC"
		}
	}

	proj, err := h.getDemoProject(r.Context())
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "demo project not initialized")
		return
	}
	suffix, _ := security.RandomHex(4)
	merchantOrderID := fmt.Sprintf("DEMO-%s", strings.ToUpper(suffix))

	o, err := h.opts.Orders.CreateOrder(r.Context(), order.CreateOrderInput{
		Project:         proj,
		MerchantOrderID: merchantOrderID,
		IdempotencyKey:  "demo:" + merchantOrderID,
		FiatCurrency:    fiatCurrency,
		FiatAmount:      fiatAmt,
		Chain:           chainID,
		Asset:           asset,
		RedirectURL:     h.opts.AppBaseURL + "/",
		NotifyURL:       h.MockWebhookURL(),
	})
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}

	writeJSON(w, http.StatusCreated, map[string]any{
		"order_id":        o.ID,
		"merchant_order":  o.MerchantOrderID,
		"checkout_token":  o.CheckoutToken,
		"checkout_url":    h.opts.AppBaseURL + "/checkout/" + o.CheckoutToken,
		"chain":           o.Chain,
		"asset":           o.Asset,
		"expected_amount": o.ExpectedAmount.String(),
		"receive_address": o.ReceiveAddress,
	})
}

func (h *Handler) handleCreateEasyPayURL(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Money string `json:"money"`
		Name  string `json:"name"`
		Type  string `json:"type"`
	}
	if r.Body != nil {
		_ = json.NewDecoder(io.LimitReader(r.Body, 1<<16)).Decode(&req)
	}
	money := strings.TrimSpace(req.Money)
	if money == "" {
		money = "9.90"
	}
	name := strings.TrimSpace(req.Name)
	if name == "" {
		name = "OpenPayGate Pro Plan (EasyPay Demo)"
	}
	epType := strings.TrimSpace(req.Type)
	if epType == "" {
		epType = "usdc_base"
	}

	proj, err := h.getDemoProject(r.Context())
	if err != nil || !proj.EasyPayEnabled || proj.EasyPaySecretEnc == "" {
		writeErr(w, http.StatusInternalServerError, "demo easypay not configured")
		return
	}
	epSecret, err := security.DecryptAESGCM(h.opts.MasterKey, proj.EasyPaySecretEnc)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "secret decrypt error")
		return
	}

	suffix, _ := security.RandomHex(4)
	params := url.Values{
		"pid":          {proj.APIKey},
		"type":         {epType},
		"out_trade_no": {"EP-DEMO-" + strings.ToUpper(suffix)},
		"notify_url":   {h.MockWebhookURL()},
		"return_url":   {h.opts.AppBaseURL + "/?easypay_done=1"},
		"name":         {name},
		"money":        {money},
		"currency":     {"USD"},
	}
	signedURL, err := security.BuildEasyPaySignedURL(h.opts.AppBaseURL+"/easypay/submit.php", params, string(epSecret))
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"easypay_url": signedURL,
	})
}

func (h *Handler) handleDemoPay(w http.ResponseWriter, r *http.Request) {
	var req struct {
		CheckoutToken string `json:"checkout_token"`
		OrderID       string `json:"order_id"`
		Mode          string `json:"mode"` // "exact" | "confirming" | "underpay"
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 1<<16)).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid json")
		return
	}

	var (
		o   *domain.Order
		err error
	)
	if tok := strings.TrimSpace(req.CheckoutToken); tok != "" {
		o, err = h.opts.Store.GetOrderByCheckoutToken(r.Context(), tok)
	} else if oid := strings.TrimSpace(req.OrderID); oid != "" {
		o, err = h.opts.Store.GetOrderByID(r.Context(), DemoTenantID, oid)
	} else {
		writeErr(w, http.StatusBadRequest, "checkout_token or order_id required")
		return
	}
	if err != nil {
		writeErr(w, http.StatusNotFound, "order not found")
		return
	}

	mode := strings.ToLower(strings.TrimSpace(req.Mode))
	if mode == "" {
		mode = "exact"
	}

	amount := o.ExpectedAmount
	autoMineBlocks := 20
	switch mode {
	case "exact":
		autoMineBlocks = o.RequiredConfirmations
		if autoMineBlocks <= 0 {
			autoMineBlocks = 20
		}
	case "confirming":
		// Mine only the 1 block from faucet /api/transfer so the order stays in `confirming` for Reorg testing.
		autoMineBlocks = 0
	case "underpay":
		// Send 60% of expected amount (guaranteed mismatch -> lands in Orphan Ledger)
		amount = o.ExpectedAmount.Mul(decimal.NewFromFloat(0.6)).Round(4)
		if amount.Equal(o.ExpectedAmount) || amount.LessThanOrEqual(decimal.Zero) {
			amount = decimal.NewFromFloat(1.2345)
		}
		autoMineBlocks = 0
	default:
		writeErr(w, http.StatusBadRequest, "invalid mode (expected exact, confirming, or underpay)")
		return
	}

	tokenKey := "base_usdc"
	if o.Chain == "bsc" && o.Asset == "USDT" {
		tokenKey = "bsc_usdt"
	} else if o.Chain == "bsc" && o.Asset == "USDC" {
		tokenKey = "bsc_usdc"
	}

	faucetOut, status, err := h.postFaucet(r.Context(), "/api/transfer", map[string]any{
		"token":    tokenKey,
		"to":       o.ReceiveAddress,
		"amount":   amount.String(),
		"snapshot": mode == "confirming",
	})
	if err != nil {
		writeErr(w, status, err.Error())
		return
	}
	if autoMineBlocks > 0 {
		_, _, _ = h.postFaucet(r.Context(), fmt.Sprintf("/api/mine?blocks=%d", autoMineBlocks), nil)
	}
	h.reorgMu.Lock()
	h.hasReorgSnapshot = mode == "confirming"
	if h.hasReorgSnapshot {
		h.reorgSnapshotAt = time.Now()
	} else {
		h.reorgSnapshotAt = time.Time{}
	}
	h.reorgMu.Unlock()
	writeJSON(w, http.StatusOK, map[string]any{
		"order_id": o.ID, "mode": mode, "sent_amount": amount.String(),
		"mined_blocks": autoMineBlocks, "tx_hash": faucetOut["tx_hash"], "block_number": faucetOut["block_number"],
		"can_reorg": mode == "confirming",
	})
}

func (h *Handler) handleDemoMine(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Blocks int `json:"blocks"`
	}
	if r.Body != nil {
		_ = json.NewDecoder(io.LimitReader(r.Body, 1<<12)).Decode(&req)
	}
	blocks := req.Blocks
	if blocks <= 0 {
		blocks = 20
	}
	if blocks > 30 {
		blocks = 30
	}
	out, status, err := h.postFaucet(r.Context(), fmt.Sprintf("/api/mine?blocks=%d", blocks), nil)
	if err != nil {
		writeErr(w, status, err.Error())
		return
	}
	h.reorgMu.Lock()
	h.hasReorgSnapshot = false
	h.reorgSnapshotAt = time.Time{}
	h.reorgMu.Unlock()
	writeJSON(w, http.StatusOK, map[string]any{
		"mined_blocks": blocks,
		"block_number": out["block_number"],
		"can_reorg":    false,
	})
}

func (h *Handler) handleDemoReorg(w http.ResponseWriter, r *http.Request) {
	h.reorgMu.Lock()
	defer h.reorgMu.Unlock()

	out, status, err := h.postFaucet(r.Context(), "/api/reorg", nil)
	if err != nil {
		writeErr(w, status, err.Error())
		return
	}
	h.hasReorgSnapshot = false
	h.reorgSnapshotAt = time.Time{}
	writeJSON(w, http.StatusOK, map[string]any{
		"reverted_tx": out["reverted_tx"], "block_number": out["block_number"],
		"can_reorg": false,
		"message":   "Chain reorg triggered via evm_revert. Scanner will detect dropped tx on next poll (~4s).",
	})
}

func (h *Handler) postFaucet(ctx context.Context, path string, body any) (map[string]any, int, error) {
	var rdr io.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		rdr = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, h.opts.FaucetURL+path, rdr)
	if err != nil {
		return nil, http.StatusInternalServerError, err
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := h.httpClient.Do(req)
	if err != nil {
		return nil, http.StatusBadGateway, fmt.Errorf("sandbox faucet unavailable: %w", err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<16))
	if resp.StatusCode >= 300 {
		var errBody map[string]string
		_ = json.Unmarshal(raw, &errBody)
		msg := errBody["error"]
		if msg == "" {
			msg = strings.TrimSpace(string(raw))
		}
		return nil, resp.StatusCode, fmt.Errorf("%s", msg)
	}
	var out map[string]any
	_ = json.Unmarshal(raw, &out)
	return out, http.StatusOK, nil
}

// HandleInternalWebhook processes signed webhook / EasyPay callbacks directly in-process
// from webhook.Dispatcher so DEMO_MODE works reliably without weakening SSRF protection.
func (h *Handler) HandleInternalWebhook(req *http.Request) (int, []byte) {
	if !h.opts.WebhookReceiverEnabled {
		return http.StatusNotFound, []byte("disabled")
	}
	status, body := h.processMockWebhook(req.Context(), req)
	return status, body
}

func (h *Handler) handleMockWebhookHTTP(w http.ResponseWriter, r *http.Request) {
	status, body := h.processMockWebhook(r.Context(), r)
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.WriteHeader(status)
	_, _ = w.Write(body)
}

func (h *Handler) processMockWebhook(ctx context.Context, r *http.Request) (int, []byte) {
	proj, err := h.getDemoProject(ctx)
	if err != nil {
		return http.StatusInternalServerError, []byte("demo project missing")
	}

	recID, _ := security.RandomHex(6)
	now := time.Now().UTC()

	// EasyPay GET callback
	if r.Method == http.MethodGet && r.URL.Query().Get("trade_no") != "" {
		q := r.URL.Query()
		sig := strings.ToLower(strings.TrimSpace(q.Get("sign")))
		verified := false
		if proj.EasyPaySecretEnc != "" {
			if secret, err := security.DecryptAESGCM(h.opts.MasterKey, proj.EasyPaySecretEnc); err == nil {
				expected := security.ComputeEasyPayMD5(q, string(secret))
				verified = subtle.ConstantTimeCompare([]byte(expected), []byte(sig)) == 1
			}
		}
		payloadBytes, _ := json.MarshalIndent(q, "", "  ")
		h.recordWebhookEvent(WebhookEventRecord{
			ID:         "whrec_" + recID,
			OrderID:    q.Get("trade_no"),
			EventType:  "easypay." + q.Get("trade_status"),
			Protocol:   "easypay_md5",
			Verified:   verified,
			Signature:  sig,
			Timestamp:  now.Format(time.RFC3339),
			Payload:    string(payloadBytes),
			ReceivedAt: now,
		})
		return http.StatusOK, []byte("success")
	}

	// Standard HMAC-SHA256 POST webhook
	rawBody, _ := io.ReadAll(io.LimitReader(r.Body, 1<<20))
	ts := r.Header.Get("X-Webhook-Timestamp")
	sig := r.Header.Get("X-Webhook-Signature")
	whID := r.Header.Get("X-Webhook-Id")

	verified := false
	if proj.WebhookSecretEnc != "" && ts != "" && sig != "" {
		if secret, err := security.DecryptAESGCM(h.opts.MasterKey, proj.WebhookSecretEnc); err == nil {
			verified = security.VerifyHMACSHA256(secret, []byte(ts+"."+string(rawBody)), sig)
		}
	}

	var parsed struct {
		Event   string `json:"event"`
		OrderID string `json:"order_id"`
		Data    struct {
			OrderID string `json:"order_id"`
		} `json:"data"`
	}
	_ = json.Unmarshal(rawBody, &parsed)
	orderID := parsed.OrderID
	if orderID == "" {
		orderID = parsed.Data.OrderID
	}

	headers := map[string]string{
		"X-Webhook-Id":        whID,
		"X-Webhook-Timestamp": ts,
		"X-Webhook-Signature": sig,
	}
	h.recordWebhookEvent(WebhookEventRecord{
		ID:         "whrec_" + recID,
		OrderID:    orderID,
		EventType:  parsed.Event,
		Protocol:   "hmac_sha256",
		Verified:   verified,
		Signature:  sig,
		Timestamp:  ts,
		Headers:    headers,
		Payload:    string(rawBody),
		ReceivedAt: now,
	})
	return http.StatusOK, []byte(`{"received":true}`)
}

func (h *Handler) recordWebhookEvent(rec WebhookEventRecord) {
	h.webhookMu.Lock()
	defer h.webhookMu.Unlock()
	if len(h.events) >= maxWebhookEvents {
		h.events = append(h.events[1:], rec)
	} else {
		h.events = append(h.events, rec)
	}
}

func (h *Handler) handleGetWebhookEvents(w http.ResponseWriter, r *http.Request) {
	orderID := strings.TrimSpace(chi.URLParam(r, "order_id"))
	h.webhookMu.RLock()
	defer h.webhookMu.RUnlock()

	out := make([]WebhookEventRecord, 0, 4)
	for i := len(h.events) - 1; i >= 0; i-- {
		if orderID == "all" || h.events[i].OrderID == orderID {
			out = append(out, h.events[i])
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"order_id": orderID,
		"events":   out,
	})
}

func (h *Handler) getDemoProject(ctx context.Context) (*domain.Project, error) {
	if p, err := h.opts.Store.GetProjectByID(ctx, DemoTenantID, DemoProjectID); err == nil {
		return p, nil
	}
	projects, err := h.opts.Store.ListProjects(ctx, DemoTenantID)
	if err != nil || len(projects) == 0 {
		return nil, domain.ErrNotFound
	}
	return projects[0], nil
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeErr(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]string{"error": msg})
}
