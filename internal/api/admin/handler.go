package admin

import (
	"encoding/csv"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/shopspring/decimal"
	"golang.org/x/crypto/bcrypt"

	"github.com/openpaygate/openpaygate/pkg/api/httputil"
	"github.com/openpaygate/openpaygate/pkg/chain"
	"github.com/openpaygate/openpaygate/pkg/domain"
	"github.com/openpaygate/openpaygate/pkg/order"
	"github.com/openpaygate/openpaygate/pkg/security"
	"github.com/openpaygate/openpaygate/pkg/settlement"
)

type Handler struct {
	store              domain.Store
	orders             *order.Service
	settlement         *settlement.Service
	masterKey          []byte
	appBaseURL         string
	cookieSecure       bool
	webhookAllowHTTP   bool
	onWebhook          func()
	healthProvider     func() any
	activeChainChecker func(chainID string) bool
	onChainReload      func(chainID string)
	rateProvider       domain.RateProvider
	onSettingsReload   func()
	usingExampleKey    bool
	totpGuard          *security.TOTPReplayGuard
	setupMu            sync.Mutex
}

var dummyBcryptHash, _ = bcrypt.GenerateFromPassword([]byte("dummy-timing-equalizer-secret"), bcrypt.DefaultCost)

func NewHandler(store domain.Store, orders *order.Service, settle *settlement.Service, masterKey []byte, appBaseURL string, cookieSecure, webhookAllowHTTP bool) *Handler {
	return &Handler{
		store: store, orders: orders, settlement: settle, masterKey: masterKey,
		appBaseURL: appBaseURL, cookieSecure: cookieSecure, webhookAllowHTTP: webhookAllowHTTP,
		totpGuard: security.NewTOTPReplayGuard(),
	}
}

func (h *Handler) SetWebhookNudge(fn func())                  { h.onWebhook = fn }
func (h *Handler) SetHealthProvider(fn func() any)            { h.healthProvider = fn }
func (h *Handler) SetActiveChainChecker(fn func(string) bool) { h.activeChainChecker = fn }
func (h *Handler) SetChainReloadHandler(fn func(string))      { h.onChainReload = fn }
func (h *Handler) SetRateProvider(rp domain.RateProvider)     { h.rateProvider = rp }
func (h *Handler) SetSettingsReloadHandler(fn func())         { h.onSettingsReload = fn }
func (h *Handler) SetUsingExampleKey(v bool)                  { h.usingExampleKey = v }

func (h *Handler) Routes() chi.Router {
	r := chi.NewRouter()
	r.Get("/status", h.status)
	r.Post("/setup", h.setupFirstAdmin)
	r.Post("/login", h.login)

	r.Group(func(r chi.Router) {
		r.Use(SessionMiddleware(h.store))
		r.Post("/logout", h.logout)
		r.Get("/me", h.me)
		r.Post("/security/password", h.changePassword)
		r.Post("/security/totp/setup", h.setupTOTP)
		r.Post("/security/totp/enable", h.enableTOTP)
		r.Post("/security/totp/disable", h.disableTOTP)

		r.Get("/health/scanners", h.scannerHealth)
		r.Get("/catalog/chains", h.listChainCatalog)
		r.Get("/chains", h.listChainConfigs)
		r.Post("/chains", h.createChainConfig)
		r.Patch("/chains/{chain_id}", h.updateChainConfig)
		r.Post("/chains/{chain_id}/test-rpc", h.testChainRPC)
		r.Post("/chains/{chain_id}/probe-token", h.probeTokenContract)
		r.Post("/chains/{chain_id}/tokens", h.createTokenConfig)
		r.Patch("/tokens/{token_id}", h.updateTokenConfig)
		r.Delete("/tokens/{token_id}", h.deleteTokenConfig)

		r.Get("/settings", h.getSystemSettings)
		r.Patch("/settings", h.updateSystemSettings)
		r.Post("/settings/rate-preview", h.previewExchangeRate)
		r.Post("/settings/test-telegram", h.testTelegramAlert)

		r.Get("/projects", h.listProjects)
		r.Post("/projects", h.createProject)
		r.Patch("/projects/{project_id}", h.updateProject)
		r.Post("/projects/{project_id}/rotate-secrets", h.rotateProjectSecrets)
		r.Get("/wallets", h.listWallets)
		r.Post("/projects/{project_id}/wallets", h.addWallet)
		r.Patch("/wallets/{wallet_id}", h.toggleWallet)
		r.Delete("/wallets/{wallet_id}", h.deleteWallet)

		r.Get("/orders", h.listOrders)
		r.Post("/orders/test", h.createTestOrder)
		r.Post("/orders/{order_id}/cancel", h.cancelOrder)
		r.Post("/orders/{order_id}/mark-paid", h.manualMarkPaid)
		r.Get("/orders/export.csv", h.exportOrdersCSV)
		r.Get("/transactions/unmatched", h.listUnmatchedTransactions)
		r.Post("/transactions/{tx_id}/bind", h.bindOrphanTransaction)
		r.Get("/webhooks", h.listWebhooks)
		r.Post("/webhooks/{webhook_id}/resend", h.resendWebhook)
	})
	return r
}

func (h *Handler) issueSession(w http.ResponseWriter, r *http.Request, userID string) (string, error) {
	sessID, err := security.RandomHex(24)
	if err != nil {
		return "", err
	}
	csrf, err := security.RandomHex(24)
	if err != nil {
		return "", err
	}
	now := time.Now().UTC()
	exp := now.Add(24 * time.Hour)
	_, _ = h.store.DeleteExpiredAdminSessions(r.Context(), now)
	if err := h.store.CreateAdminSession(r.Context(), &domain.AdminSession{
		ID: sessID, UserID: userID, CSRFToken: csrf, ExpiresAt: exp, CreatedAt: now,
	}); err != nil {
		return "", err
	}
	SetSessionCookie(w, sessID, exp, h.cookieSecure)
	return csrf, nil
}

func (h *Handler) genEncryptedSecret(bytes int) (plain, enc string, err error) {
	plain, err = security.RandomHex(bytes)
	if err != nil {
		return "", "", err
	}
	enc, err = security.EncryptAESGCM(h.masterKey, []byte(plain))
	return plain, enc, err
}

func (h *Handler) status(w http.ResponseWriter, r *http.Request) {
	cnt, err := h.store.CountAdminUsers(r.Context())
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "db error")
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"initialized": cnt > 0})
}

func (h *Handler) setupFirstAdmin(w http.ResponseWriter, r *http.Request) {
	h.setupMu.Lock()
	defer h.setupMu.Unlock()

	cnt, err := h.store.CountAdminUsers(r.Context())
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "db error")
		return
	}
	if cnt > 0 {
		writeErr(w, http.StatusForbidden, "admin already initialized")
		return
	}
	var req struct {
		Username string `json:"username"`
		Password string `json:"password"`
	}
	if err := httputil.DecodeJSON(w, r, &req, 16<<10); err != nil || len(req.Username) < 3 || len(req.Password) < 10 {
		writeErr(w, http.StatusBadRequest, "username (>=3 chars) and strong password (>=10 chars) required")
		return
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(req.Password), bcrypt.DefaultCost)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "hash error")
		return
	}
	uid, err := security.RandomHex(10)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "entropy error")
		return
	}
	now := time.Now().UTC()
	if err := h.store.CreateAdminUser(r.Context(), &domain.AdminUser{
		ID: "adm_" + uid, Username: strings.TrimSpace(req.Username), PasswordHash: string(hash), CreatedAt: now, UpdatedAt: now,
	}); err != nil {
		writeErr(w, http.StatusConflict, "failed to create admin")
		return
	}
	writeJSON(w, http.StatusCreated, map[string]string{"status": "initialized"})
}

func (h *Handler) login(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Username string `json:"username"`
		Password string `json:"password"`
		TOTPCode string `json:"totp_code"`
	}
	if err := httputil.DecodeJSON(w, r, &req, 16<<10); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid json")
		return
	}
	u, err := h.store.GetAdminUserByUsername(r.Context(), strings.TrimSpace(req.Username))
	if err != nil {
		_ = bcrypt.CompareHashAndPassword(dummyBcryptHash, []byte(req.Password))
		writeErr(w, http.StatusUnauthorized, "invalid credentials")
		return
	}
	if bcrypt.CompareHashAndPassword([]byte(u.PasswordHash), []byte(req.Password)) != nil {
		writeErr(w, http.StatusUnauthorized, "invalid credentials")
		return
	}
	if u.TOTPEnabled {
		if strings.TrimSpace(req.TOTPCode) == "" {
			writeJSON(w, http.StatusUnauthorized, map[string]any{"error": "totp code required", "totp_required": true})
			return
		}
		secretBytes, err := security.DecryptAESGCM(h.masterKey, u.TOTPSecretEnc)
		if err != nil || !h.totpGuard.VerifyOnce(u.ID, string(secretBytes), strings.TrimSpace(req.TOTPCode), time.Now().UTC()) {
			writeJSON(w, http.StatusUnauthorized, map[string]any{"error": "invalid totp code", "totp_required": true})
			return
		}
	}
	csrf, err := h.issueSession(w, r, u.ID)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "failed to create session")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"user_id": u.ID, "username": u.Username, "totp_enabled": u.TOTPEnabled, "csrf_token": csrf,
	})
}

func (h *Handler) logout(w http.ResponseWriter, r *http.Request) {
	if sess, ok := SessionFromContext(r.Context()); ok {
		_ = h.store.DeleteAdminSession(r.Context(), sess.ID)
	}
	SetSessionCookie(w, "", time.Unix(0, 0), h.cookieSecure)
	writeJSON(w, http.StatusOK, map[string]string{"status": "logged_out"})
}

func (h *Handler) me(w http.ResponseWriter, r *http.Request) {
	sess, _ := SessionFromContext(r.Context())
	u, err := h.store.GetAdminUserByID(r.Context(), sess.UserID)
	if err != nil {
		writeErr(w, http.StatusUnauthorized, "admin user not found")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"user_id": sess.UserID, "username": u.Username, "totp_enabled": u.TOTPEnabled,
		"csrf_token": sess.CSRFToken, "using_example_key": h.usingExampleKey,
	})
}

func (h *Handler) changePassword(w http.ResponseWriter, r *http.Request) {
	sess, _ := SessionFromContext(r.Context())
	var req struct {
		CurrentPassword string `json:"current_password"`
		NewPassword     string `json:"new_password"`
	}
	if err := httputil.DecodeJSON(w, r, &req, 16<<10); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid json")
		return
	}
	if len(req.NewPassword) < 10 {
		writeErr(w, http.StatusBadRequest, "new password must be at least 10 characters")
		return
	}
	u, err := h.store.GetAdminUserByID(r.Context(), sess.UserID)
	if err != nil {
		writeErr(w, http.StatusNotFound, "admin user not found")
		return
	}
	if bcrypt.CompareHashAndPassword([]byte(u.PasswordHash), []byte(req.CurrentPassword)) != nil {
		writeErr(w, http.StatusUnauthorized, "current password is incorrect")
		return
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(req.NewPassword), bcrypt.DefaultCost)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "hash error")
		return
	}
	u.PasswordHash, u.MustChangePassword, u.UpdatedAt = string(hash), false, time.Now().UTC()
	if err := h.store.UpdateAdminUser(r.Context(), u); err != nil {
		writeErr(w, http.StatusInternalServerError, "failed to update password")
		return
	}
	_ = h.store.DeleteAdminSessionsByUser(r.Context(), u.ID)
	if newCSRF, err := h.issueSession(w, r, u.ID); err == nil {
		writeJSON(w, http.StatusOK, map[string]string{"status": "password_updated", "csrf_token": newCSRF})
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "password_updated"})
}

func (h *Handler) setupTOTP(w http.ResponseWriter, r *http.Request) {
	sess, _ := SessionFromContext(r.Context())
	u, err := h.store.GetAdminUserByID(r.Context(), sess.UserID)
	if err != nil {
		writeErr(w, http.StatusNotFound, "admin user not found")
		return
	}
	if u.TOTPEnabled {
		var req struct {
			Password string `json:"password"`
			TOTPCode string `json:"totp_code"`
		}
		if err := httputil.DecodeJSON(w, r, &req, 16<<10); err != nil {
			writeErr(w, http.StatusBadRequest, "password and current totp_code required to reset active 2FA")
			return
		}
		if bcrypt.CompareHashAndPassword([]byte(u.PasswordHash), []byte(req.Password)) != nil {
			writeErr(w, http.StatusUnauthorized, "password is incorrect")
			return
		}
		curSecret, decErr := security.DecryptAESGCM(h.masterKey, u.TOTPSecretEnc)
		if decErr != nil || !h.totpGuard.VerifyOnce(u.ID, string(curSecret), strings.TrimSpace(req.TOTPCode), time.Now().UTC()) {
			writeErr(w, http.StatusUnauthorized, "valid current totp_code required")
			return
		}
	}
	secret, err := security.GenerateTOTPSecret()
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "failed to generate totp secret")
		return
	}
	enc, err := security.EncryptAESGCM(h.masterKey, []byte(secret))
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "encrypt error")
		return
	}
	u.TOTPSecretEnc, u.TOTPEnabled, u.UpdatedAt = enc, false, time.Now().UTC()
	if err := h.store.UpdateAdminUser(r.Context(), u); err != nil {
		writeErr(w, http.StatusInternalServerError, "failed to save totp secret")
		return
	}
	otpauth := fmt.Sprintf("otpauth://totp/OpenPayGate:%s?secret=%s&issuer=OpenPayGate", url.PathEscape(u.Username), secret)
	writeJSON(w, http.StatusOK, map[string]string{"secret": secret, "otpauth_uri": otpauth})
}

func (h *Handler) enableTOTP(w http.ResponseWriter, r *http.Request) {
	sess, _ := SessionFromContext(r.Context())
	var req struct {
		Code string `json:"code"`
	}
	if err := httputil.DecodeJSON(w, r, &req, 16<<10); err != nil || strings.TrimSpace(req.Code) == "" {
		writeErr(w, http.StatusBadRequest, "6-digit totp code required")
		return
	}
	u, err := h.store.GetAdminUserByID(r.Context(), sess.UserID)
	if err != nil || u.TOTPSecretEnc == "" {
		writeErr(w, http.StatusBadRequest, "totp setup not initiated")
		return
	}
	secretBytes, err := security.DecryptAESGCM(h.masterKey, u.TOTPSecretEnc)
	if err != nil || !h.totpGuard.VerifyOnce(u.ID, string(secretBytes), strings.TrimSpace(req.Code), time.Now().UTC()) {
		writeErr(w, http.StatusBadRequest, "invalid totp code")
		return
	}
	u.TOTPEnabled, u.UpdatedAt = true, time.Now().UTC()
	if err := h.store.UpdateAdminUser(r.Context(), u); err != nil {
		writeErr(w, http.StatusInternalServerError, "failed to enable totp")
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"totp_enabled": true})
}

func (h *Handler) disableTOTP(w http.ResponseWriter, r *http.Request) {
	sess, _ := SessionFromContext(r.Context())
	var req struct {
		Password string `json:"password"`
	}
	if err := httputil.DecodeJSON(w, r, &req, 16<<10); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid json")
		return
	}
	u, err := h.store.GetAdminUserByID(r.Context(), sess.UserID)
	if err != nil {
		writeErr(w, http.StatusNotFound, "admin user not found")
		return
	}
	if bcrypt.CompareHashAndPassword([]byte(u.PasswordHash), []byte(req.Password)) != nil {
		writeErr(w, http.StatusUnauthorized, "password is incorrect")
		return
	}
	u.TOTPEnabled, u.TOTPSecretEnc, u.UpdatedAt = false, "", time.Now().UTC()
	if err := h.store.UpdateAdminUser(r.Context(), u); err != nil {
		writeErr(w, http.StatusInternalServerError, "failed to disable totp")
		return
	}
	// Revoke all other sessions when 2FA is disabled and rotate caller's session.
	_ = h.store.DeleteAdminSessionsByUser(r.Context(), u.ID)
	if newCSRF, err := h.issueSession(w, r, u.ID); err == nil {
		writeJSON(w, http.StatusOK, map[string]any{"totp_enabled": false, "csrf_token": newCSRF})
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"totp_enabled": false})
}

func (h *Handler) listProjects(w http.ResponseWriter, r *http.Request) {
	list, err := h.store.ListProjects(r.Context(), "default")
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "db error")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": list})
}

func (h *Handler) createProject(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Name           string `json:"name"`
		WebhookURL     string `json:"webhook_url"`
		EasyPayEnabled bool   `json:"easypay_enabled"`
	}
	if err := httputil.DecodeJSON(w, r, &req, 32<<10); err != nil || strings.TrimSpace(req.Name) == "" {
		writeErr(w, http.StatusBadRequest, "project name is required")
		return
	}
	if req.WebhookURL != "" {
		if err := security.ValidateWebhookURL(req.WebhookURL, h.webhookAllowHTTP); err != nil {
			writeErr(w, http.StatusBadRequest, err.Error())
			return
		}
	}
	pidHex, err := security.RandomHex(8)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "entropy error")
		return
	}
	apiKeyHex, err := security.RandomHex(12)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "entropy error")
		return
	}
	apiSecret, apiSecretEnc, err := h.genEncryptedSecret(24)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "encrypt error")
		return
	}
	whSecret, whSecretEnc, err := h.genEncryptedSecret(24)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "encrypt error")
		return
	}
	epSecret, epSecretEnc := "", ""
	if req.EasyPayEnabled {
		if epSecret, epSecretEnc, err = h.genEncryptedSecret(16); err != nil {
			writeErr(w, http.StatusInternalServerError, "encrypt error")
			return
		}
	}
	p := &domain.Project{
		ID: "proj_" + pidHex, TenantID: "default", Name: strings.TrimSpace(req.Name),
		APIKey: "pk_" + apiKeyHex, APISecretEnc: apiSecretEnc, WebhookURL: strings.TrimSpace(req.WebhookURL),
		WebhookSecretEnc: whSecretEnc, EasyPayEnabled: req.EasyPayEnabled, EasyPaySecretEnc: epSecretEnc,
		OrderTTLSeconds: 1800, GracePeriodSeconds: 1800, CreatedAt: time.Now().UTC(),
	}
	if err := h.store.CreateProject(r.Context(), p); err != nil {
		writeErr(w, http.StatusConflict, err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{
		"project_id": p.ID, "name": p.Name, "api_key": p.APIKey,
		"api_secret": apiSecret, "webhook_secret": whSecret,
		"easypay_enabled": p.EasyPayEnabled, "easypay_secret": epSecret,
	})
}

func (h *Handler) updateProject(w http.ResponseWriter, r *http.Request) {
	proj, err := h.store.GetProjectByID(r.Context(), "default", chi.URLParam(r, "project_id"))
	if err != nil {
		writeErr(w, http.StatusNotFound, "project not found")
		return
	}
	var req struct {
		Name               *string `json:"name"`
		WebhookURL         *string `json:"webhook_url"`
		EasyPayEnabled     *bool   `json:"easypay_enabled"`
		OrderTTLSeconds    *int    `json:"order_ttl_seconds"`
		GracePeriodSeconds *int    `json:"grace_period_seconds"`
	}
	if err := httputil.DecodeJSON(w, r, &req, 32<<10); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid json")
		return
	}
	if req.Name != nil && strings.TrimSpace(*req.Name) != "" {
		proj.Name = strings.TrimSpace(*req.Name)
	}
	if req.WebhookURL != nil {
		u := strings.TrimSpace(*req.WebhookURL)
		if u != "" {
			if err := security.ValidateWebhookURL(u, h.webhookAllowHTTP); err != nil {
				writeErr(w, http.StatusBadRequest, err.Error())
				return
			}
		}
		proj.WebhookURL = u
	}
	if req.OrderTTLSeconds != nil {
		if *req.OrderTTLSeconds < 60 || *req.OrderTTLSeconds > 86400 {
			writeErr(w, http.StatusBadRequest, "order_ttl_seconds must be between 60 and 86400")
			return
		}
		proj.OrderTTLSeconds = *req.OrderTTLSeconds
	}
	if req.GracePeriodSeconds != nil {
		if *req.GracePeriodSeconds < 0 || *req.GracePeriodSeconds > 86400 {
			writeErr(w, http.StatusBadRequest, "grace_period_seconds must be between 0 and 86400")
			return
		}
		proj.GracePeriodSeconds = *req.GracePeriodSeconds
	}
	newEasyPaySecret := ""
	if req.EasyPayEnabled != nil {
		proj.EasyPayEnabled = *req.EasyPayEnabled
		if proj.EasyPayEnabled && proj.EasyPaySecretEnc == "" {
			var enc string
			if newEasyPaySecret, enc, err = h.genEncryptedSecret(16); err != nil {
				writeErr(w, http.StatusInternalServerError, "encrypt error")
				return
			}
			proj.EasyPaySecretEnc = enc
		}
	}
	if err := h.store.UpdateProject(r.Context(), proj); err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"project_id": proj.ID, "name": proj.Name, "webhook_url": proj.WebhookURL,
		"easypay_enabled": proj.EasyPayEnabled, "easypay_secret": newEasyPaySecret,
		"order_ttl_seconds": proj.OrderTTLSeconds, "grace_period_seconds": proj.GracePeriodSeconds,
	})
}

func (h *Handler) rotateProjectSecrets(w http.ResponseWriter, r *http.Request) {
	proj, err := h.store.GetProjectByID(r.Context(), "default", chi.URLParam(r, "project_id"))
	if err != nil {
		writeErr(w, http.StatusNotFound, "project not found")
		return
	}
	apiSecret, apiSecretEnc, err := h.genEncryptedSecret(24)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "encrypt error")
		return
	}
	whSecret, whSecretEnc, err := h.genEncryptedSecret(24)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "encrypt error")
		return
	}
	proj.APISecretEnc, proj.WebhookSecretEnc = apiSecretEnc, whSecretEnc
	epSecret := ""
	if proj.EasyPayEnabled {
		var epEnc string
		if epSecret, epEnc, err = h.genEncryptedSecret(16); err != nil {
			writeErr(w, http.StatusInternalServerError, "encrypt error")
			return
		}
		proj.EasyPaySecretEnc = epEnc
	}
	if err := h.store.UpdateProject(r.Context(), proj); err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"project_id": proj.ID, "name": proj.Name, "api_key": proj.APIKey,
		"api_secret": apiSecret, "webhook_secret": whSecret,
		"easypay_enabled": proj.EasyPayEnabled, "easypay_secret": epSecret,
	})
}

func (h *Handler) addWallet(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Chain   string `json:"chain"`
		Asset   string `json:"asset"`
		Address string `json:"address"`
	}
	if err := httputil.DecodeJSON(w, r, &req, 16<<10); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid json")
		return
	}
	cm, tm, err := chain.GetToken(req.Chain, req.Asset)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	normAddr, err := chain.NormalizeAddress(cm.ID, req.Address)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	wid, err := security.RandomHex(8)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "entropy error")
		return
	}
	wa := &domain.WalletAddress{
		ID: "wal_" + wid, TenantID: "default", ProjectID: chi.URLParam(r, "project_id"),
		Chain: cm.ID, Asset: tm.Symbol, Address: normAddr,
		Mode: domain.AddressModeFingerprint, IsEnabled: true, CreatedAt: time.Now().UTC(),
	}
	if err := h.store.CreateWalletAddress(r.Context(), wa); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, wa)
}

func (h *Handler) listWallets(w http.ResponseWriter, r *http.Request) {
	list, err := h.store.ListWallets(r.Context(), "default")
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "db error")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": list})
}

func (h *Handler) toggleWallet(w http.ResponseWriter, r *http.Request) {
	walletID := chi.URLParam(r, "wallet_id")
	var req struct {
		IsEnabled bool `json:"is_enabled"`
	}
	if err := httputil.DecodeJSON(w, r, &req, 8<<10); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid json")
		return
	}
	if err := h.store.SetWalletEnabled(r.Context(), "default", walletID, req.IsEnabled); err != nil {
		writeErr(w, http.StatusNotFound, "wallet not found")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"wallet_id": walletID, "is_enabled": req.IsEnabled})
}

func (h *Handler) deleteWallet(w http.ResponseWriter, r *http.Request) {
	if err := h.store.DeleteWalletAddress(r.Context(), "default", chi.URLParam(r, "wallet_id")); err != nil {
		if errors.Is(err, domain.ErrConflict) {
			writeErr(w, http.StatusConflict, err.Error())
			return
		}
		writeErr(w, http.StatusNotFound, "wallet not found")
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "deleted"})
}

func (h *Handler) scannerHealth(w http.ResponseWriter, _ *http.Request) {
	if h.healthProvider == nil {
		writeJSON(w, http.StatusOK, map[string]any{"items": []any{}})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": h.healthProvider()})
}

func (h *Handler) listChainCatalog(w http.ResponseWriter, _ *http.Request) {
	type catalogToken struct {
		Symbol           string `json:"symbol"`
		ContractAddress  string `json:"contract_address"`
		Decimals         uint8  `json:"decimals"`
		IsEnabled        bool   `json:"is_enabled"`
		ExplorerTokenURL string `json:"explorer_token_url,omitempty"`
	}
	type catalogChain struct {
		ID                    string         `json:"id"`
		Name                  string         `json:"name"`
		Family                string         `json:"family"`
		TokenStandard         string         `json:"token_standard"`
		EVMChainID            uint64         `json:"evm_chain_id,omitempty"`
		RequiredConfirmations int            `json:"required_confirmations"`
		IsEnabled             bool           `json:"is_enabled"`
		ScannerActive         bool           `json:"scanner_active"`
		Tokens                []catalogToken `json:"tokens"`
	}

	chains := chain.ListChains()
	items := make([]catalogChain, 0, len(chains))
	for _, cm := range chains {
		symbols := make([]string, 0, len(cm.Tokens))
		for sym := range cm.Tokens {
			symbols = append(symbols, sym)
		}
		sort.Strings(symbols)
		tokens := make([]catalogToken, 0, len(symbols))
		for _, sym := range symbols {
			if tm := cm.Tokens[sym]; tm.IsEnabled {
				tokens = append(tokens, catalogToken{
					Symbol: tm.Symbol, ContractAddress: tm.ContractAddress, Decimals: tm.Decimals,
					IsEnabled: tm.IsEnabled, ExplorerTokenURL: cm.ExplorerTokenURL(tm.ContractAddress),
				})
			}
		}
		items = append(items, catalogChain{
			ID: cm.ID, Name: cm.Name, Family: string(cm.Family), TokenStandard: cm.TokenStandard,
			EVMChainID: cm.EVMChainID, RequiredConfirmations: cm.RequiredConfirmations,
			IsEnabled: cm.IsEnabled, ScannerActive: h.activeChainChecker != nil && h.activeChainChecker(cm.ID), Tokens: tokens,
		})
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
}

func (h *Handler) createTestOrder(w http.ResponseWriter, r *http.Request) {
	var req struct {
		ProjectID    string `json:"project_id"`
		FiatCurrency string `json:"fiat_currency"`
		FiatAmount   string `json:"fiat_amount"`
		Chain        string `json:"chain"`
		Asset        string `json:"asset"`
	}
	if err := httputil.DecodeJSON(w, r, &req, 16<<10); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid json")
		return
	}
	proj, err := h.store.GetProjectByID(r.Context(), "default", req.ProjectID)
	if err != nil {
		writeErr(w, http.StatusNotFound, "project not found")
		return
	}
	amt, err := decimal.NewFromString(strings.TrimSpace(req.FiatAmount))
	if err != nil || amt.LessThanOrEqual(decimal.Zero) {
		writeErr(w, http.StatusBadRequest, "valid positive amount required")
		return
	}
	if req.FiatCurrency == "" {
		req.FiatCurrency = "USD"
	}
	refHex, err := security.RandomHex(4)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "entropy error")
		return
	}
	o, err := h.orders.CreateOrder(r.Context(), order.CreateOrderInput{
		Project: proj, MerchantOrderID: "TEST-" + strings.ToUpper(refHex), IdempotencyKey: "admin-test-" + refHex,
		FiatCurrency: req.FiatCurrency, FiatAmount: amt, Chain: req.Chain, Asset: req.Asset,
	})
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{
		"order_id": o.ID, "checkout_token": o.CheckoutToken, "checkout_url": h.appBaseURL + "/checkout/" + o.CheckoutToken,
		"expected_amount": o.ExpectedAmount.String(), "status": string(o.Status),
	})
}

func (h *Handler) listOrders(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	limit, _ := strconv.Atoi(q.Get("limit"))
	if limit <= 0 || limit > 200 {
		limit = 20
	}
	offset, _ := strconv.Atoi(q.Get("offset"))
	offset = max(offset, 0)
	list, total, err := h.store.ListOrdersFiltered(r.Context(), "default", domain.OrderFilter{
		ProjectID: strings.TrimSpace(q.Get("project_id")),
		Status:    strings.TrimSpace(q.Get("status")),
		Query:     strings.TrimSpace(q.Get("q")),
		Limit:     limit,
		Offset:    offset,
	})
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "db error")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": list, "total": total, "limit": limit, "offset": offset})
}

func (h *Handler) cancelOrder(w http.ResponseWriter, r *http.Request) {
	if err := h.settlement.CancelOrder(r.Context(), "default", chi.URLParam(r, "order_id")); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "cancelled"})
}

func (h *Handler) manualMarkPaid(w http.ResponseWriter, r *http.Request) {
	if err := h.settlement.ManualMarkPaid(r.Context(), "default", chi.URLParam(r, "order_id")); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "paid"})
}

func (h *Handler) listUnmatchedTransactions(w http.ResponseWriter, r *http.Request) {
	list, err := h.store.ListUnmatchedTransactions(r.Context(), "default", 50)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "db error")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": list})
}

func (h *Handler) bindOrphanTransaction(w http.ResponseWriter, r *http.Request) {
	var req struct {
		OrderID string `json:"order_id"`
	}
	if err := httputil.DecodeJSON(w, r, &req, 16<<10); err != nil || strings.TrimSpace(req.OrderID) == "" {
		writeErr(w, http.StatusBadRequest, "order_id required")
		return
	}
	if err := h.settlement.ManualBindOrphanTx(r.Context(), "default", chi.URLParam(r, "tx_id"), req.OrderID); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "bound_and_paid"})
}

func (h *Handler) exportOrdersCSV(w http.ResponseWriter, r *http.Request) {
	const (
		chunkSize = 500
		maxRows   = 10000
	)
	q := r.URL.Query()
	baseFilter := domain.OrderFilter{
		ProjectID: strings.TrimSpace(q.Get("project_id")),
		Status:    strings.TrimSpace(q.Get("status")),
		Query:     strings.TrimSpace(q.Get("q")),
		Limit:     chunkSize,
	}

	firstChunk, _, err := h.store.ListOrdersFiltered(r.Context(), "default", baseFilter)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "db error")
		return
	}

	filename := fmt.Sprintf("openpaygate-orders-%s.csv", time.Now().UTC().Format("2006-01-02"))
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s"`, filename))
	// UTF-8 BOM for seamless Excel compatibility with non-ASCII merchant order IDs.
	_, _ = w.Write([]byte{0xEF, 0xBB, 0xBF})

	cw := csv.NewWriter(w)
	_ = cw.Write([]string{
		"order_id", "project_id", "merchant_order_id", "fiat_currency", "fiat_amount",
		"locked_rate", "chain", "asset", "receive_address", "expected_amount",
		"paid_amount", "status", "created_at", "paid_at",
	})

	writeChunk := func(items []*domain.Order) {
		for _, o := range items {
			paidAt := ""
			if o.PaidAt != nil {
				paidAt = o.PaidAt.UTC().Format(time.RFC3339)
			}
			_ = cw.Write([]string{
				httputil.SafeCSVCell(o.ID),
				httputil.SafeCSVCell(o.ProjectID),
				httputil.SafeCSVCell(o.MerchantOrderID),
				httputil.SafeCSVCell(o.FiatCurrency),
				o.FiatAmount.String(),
				o.LockedRate.String(),
				httputil.SafeCSVCell(o.Chain),
				httputil.SafeCSVCell(o.Asset),
				httputil.SafeCSVCell(o.ReceiveAddress),
				o.ExpectedAmount.String(),
				o.PaidAmount.String(),
				string(o.Status),
				o.CreatedAt.UTC().Format(time.RFC3339),
				paidAt,
			})
		}
		cw.Flush()
	}

	writeChunk(firstChunk)
	for offset := len(firstChunk); len(firstChunk) == chunkSize && offset < maxRows; offset += len(firstChunk) {
		f := baseFilter
		f.Offset = offset
		if remaining := maxRows - offset; remaining < f.Limit {
			f.Limit = remaining
		}
		chunk, _, err := h.store.ListOrdersFiltered(r.Context(), "default", f)
		if err != nil || len(chunk) == 0 {
			break
		}
		writeChunk(chunk)
		firstChunk = chunk
	}
}

func (h *Handler) listWebhooks(w http.ResponseWriter, r *http.Request) {
	list, err := h.store.ListWebhookDeliveries(r.Context(), "default", 100)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "db error")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": list})
}

func (h *Handler) resendWebhook(w http.ResponseWriter, r *http.Request) {
	d, err := h.store.GetWebhookDeliveryByID(r.Context(), chi.URLParam(r, "webhook_id"))
	if err != nil || d.TenantID != "default" {
		writeErr(w, http.StatusNotFound, "webhook delivery not found")
		return
	}
	d.Status, d.AttemptCount, d.LockedUntil, d.NextRetryAt, d.LastError = domain.WebhookStatusPending, 0, nil, time.Now().UTC(), ""
	if err := h.store.UpdateWebhookDelivery(r.Context(), d); err != nil {
		writeErr(w, http.StatusInternalServerError, "failed to re-enqueue webhook")
		return
	}
	if h.onWebhook != nil {
		h.onWebhook()
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "requeued"})
}

func writeJSON(w http.ResponseWriter, status int, v any)     { httputil.WriteJSON(w, status, v) }
func writeErr(w http.ResponseWriter, status int, msg string) { httputil.WriteErr(w, status, msg) }
