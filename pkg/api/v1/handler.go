package v1

import (
	"bytes"
	"container/list"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"
	"github.com/shopspring/decimal"

	"github.com/openpaygate/openpaygate/pkg/api/httputil"
	"github.com/openpaygate/openpaygate/pkg/chain"
	"github.com/openpaygate/openpaygate/pkg/domain"
	"github.com/openpaygate/openpaygate/pkg/events"
	"github.com/openpaygate/openpaygate/pkg/order"
	"github.com/openpaygate/openpaygate/pkg/security"
)

type ctxKey string

const (
	projectCtxKey      ctxKey = "auth_project"
	maxSSEPerIP               = 16
	authCacheTTL              = 30 * time.Second
	authCacheMaxEntries       = 512
	sseHeartbeatFreq          = 25 * time.Second
)

type cachedAuthProject struct {
	apiKey    string
	project   *domain.Project
	secret    []byte
	expiresAt time.Time
}

type Handler struct {
	store                   domain.Store
	orders                  *order.Service
	masterKey               []byte
	appBaseURL              string
	activeChainChecker      func(chainID string) bool
	tenantStatusChecker     func(ctx context.Context, tenantID string) error
	checkoutBaseURLResolver func(ctx context.Context, proj *domain.Project) string
	hub                     *events.OrderHub

	authMu      sync.Mutex
	authCache   map[string]*list.Element
	authLRUList *list.List

	sseMu    sync.Mutex
	ssePerIP map[string]int
}

func NewHandler(store domain.Store, orders *order.Service, masterKey []byte, appBaseURL string) *Handler {
	return &Handler{
		store:       store,
		orders:      orders,
		masterKey:   masterKey,
		appBaseURL:  appBaseURL,
		authCache:   make(map[string]*list.Element),
		authLRUList: list.New(),
		ssePerIP:    make(map[string]int),
	}
}

func (h *Handler) SetActiveChainChecker(fn func(chainID string) bool) { h.activeChainChecker = fn }
func (h *Handler) SetTenantStatusChecker(fn func(ctx context.Context, tenantID string) error) {
	h.tenantStatusChecker = fn
}
func (h *Handler) SetCheckoutBaseURLResolver(fn func(ctx context.Context, proj *domain.Project) string) {
	h.checkoutBaseURLResolver = fn
}
func (h *Handler) SetOrderHub(hub *events.OrderHub) { h.hub = hub }

// InvalidateProjectCache immediately evicts apiKey from the bounded auth LRU cache
// (call on API key rotation, secret update, or project revocation).
func (h *Handler) InvalidateProjectCache(apiKey string) {
	h.authMu.Lock()
	defer h.authMu.Unlock()
	if el, ok := h.authCache[apiKey]; ok {
		h.authLRUList.Remove(el)
		delete(h.authCache, apiKey)
	}
}

func (h *Handler) Routes() chi.Router {
	r := chi.NewRouter()
	r.Group(func(r chi.Router) {
		r.Use(middleware.Timeout(60 * time.Second))
		r.Get("/ping", func(w http.ResponseWriter, _ *http.Request) {
			httputil.WriteJSON(w, http.StatusOK, map[string]string{"service": "openpaygate", "version": "0.1.0"})
		})
		r.Group(func(r chi.Router) {
			r.Use(h.hmacAuthMiddleware)
			r.Post("/orders", h.createOrder)
			r.Get("/orders/{order_id}", h.getOrder)
		})
		r.Get("/checkout/{checkout_token}/state", h.getCheckoutState)
		r.Post("/checkout/{checkout_token}/select", h.selectCheckoutChannel)
	})
	// Long-lived event-driven SSE stream (excluded from 60s timeout).
	r.Get("/checkout/{checkout_token}/events", h.streamCheckoutEvents)
	return r
}

func (h *Handler) lookupAuthProject(ctx context.Context, apiKey string) (*domain.Project, []byte, error) {
	now := time.Now()
	h.authMu.Lock()
	if el, ok := h.authCache[apiKey]; ok {
		entry := el.Value.(*cachedAuthProject)
		if now.Before(entry.expiresAt) {
			h.authLRUList.MoveToFront(el)
			proj, secret := entry.project, entry.secret
			h.authMu.Unlock()
			return proj, secret, nil
		}
		h.authLRUList.Remove(el)
		delete(h.authCache, apiKey)
	}
	h.authMu.Unlock()

	proj, err := h.store.GetProjectByAPIKey(ctx, apiKey)
	if err != nil {
		return nil, nil, err
	}
	secret, err := security.DecryptAESGCM(h.masterKey, proj.APISecretEnc)
	if err != nil {
		return nil, nil, err
	}
	h.authMu.Lock()
	if el, ok := h.authCache[apiKey]; ok {
		entry := el.Value.(*cachedAuthProject)
		entry.project = proj
		entry.secret = secret
		entry.expiresAt = now.Add(authCacheTTL)
		h.authLRUList.MoveToFront(el)
	} else {
		el := h.authLRUList.PushFront(&cachedAuthProject{
			apiKey: apiKey, project: proj, secret: secret, expiresAt: now.Add(authCacheTTL),
		})
		h.authCache[apiKey] = el
		if h.authLRUList.Len() > authCacheMaxEntries {
			if tail := h.authLRUList.Back(); tail != nil {
				evicted := h.authLRUList.Remove(tail).(*cachedAuthProject)
				delete(h.authCache, evicted.apiKey)
			}
		}
	}
	h.authMu.Unlock()
	return proj, secret, nil
}

func (h *Handler) hmacAuthMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		apiKey := r.Header.Get("X-API-Key")
		tsStr := r.Header.Get("X-Timestamp")
		sig := r.Header.Get("X-Signature")
		if apiKey == "" || tsStr == "" || sig == "" {
			httputil.WriteErr(w, http.StatusUnauthorized, "missing auth headers")
			return
		}
		ts, err := strconv.ParseInt(tsStr, 10, 64)
		if err != nil || math.Abs(float64(time.Now().Unix()-ts)) > 300 {
			httputil.WriteErr(w, http.StatusUnauthorized, "timestamp expired or invalid")
			return
		}
		proj, secret, err := h.lookupAuthProject(r.Context(), apiKey)
		if err != nil {
			httputil.WriteErr(w, http.StatusUnauthorized, "invalid api key")
			return
		}
		bodyBytes, err := io.ReadAll(io.LimitReader(r.Body, 1<<20))
		if err != nil {
			httputil.WriteErr(w, http.StatusBadRequest, "failed to read body")
			return
		}
		r.Body = io.NopCloser(bytes.NewReader(bodyBytes))

		signingPayload := tsStr + "." + r.Method + "." + r.URL.Path + "." + string(bodyBytes)
		if !security.VerifyHMACSHA256(secret, []byte(signingPayload), sig) {
			httputil.WriteErr(w, http.StatusUnauthorized, "invalid signature")
			return
		}
		if h.tenantStatusChecker != nil {
			if err := h.tenantStatusChecker(r.Context(), proj.TenantID); err != nil {
				handleDomainError(w, err)
				return
			}
		}
		next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), projectCtxKey, proj)))
	})
}

func (h *Handler) createOrder(w http.ResponseWriter, r *http.Request) {
	proj := r.Context().Value(projectCtxKey).(*domain.Project)
	var req struct {
		MerchantOrderID string          `json:"merchant_order_id"`
		FiatCurrency    string          `json:"fiat_currency"`
		FiatAmount      string          `json:"fiat_amount"`
		Chain           string          `json:"chain"`
		Asset           string          `json:"asset"`
		RedirectURL     string          `json:"redirect_url"`
		NotifyURL       string          `json:"notify_url"`
		Metadata        json.RawMessage `json:"metadata"`
	}
	if err := httputil.DecodeJSON(w, r, &req, 1<<20); err != nil {
		httputil.WriteErr(w, http.StatusBadRequest, "invalid json body")
		return
	}
	amt, err := decimal.NewFromString(req.FiatAmount)
	if err != nil {
		httputil.WriteErr(w, http.StatusBadRequest, "invalid fiat_amount")
		return
	}
	o, err := h.orders.CreateOrder(r.Context(), order.CreateOrderInput{
		Project: proj, MerchantOrderID: req.MerchantOrderID,
		IdempotencyKey: r.Header.Get("Idempotency-Key"),
		FiatCurrency:   req.FiatCurrency, FiatAmount: amt,
		Chain: req.Chain, Asset: req.Asset,
		RedirectURL: req.RedirectURL, NotifyURL: req.NotifyURL, MetadataJSON: string(req.Metadata),
	})
	if err != nil {
		handleDomainError(w, err)
		return
	}
	httputil.WriteJSON(w, http.StatusCreated, h.formatOrderResponse(r.Context(), proj, o))
}

func (h *Handler) getOrder(w http.ResponseWriter, r *http.Request) {
	proj := r.Context().Value(projectCtxKey).(*domain.Project)
	o, err := h.store.GetOrderByID(r.Context(), proj.TenantID, chi.URLParam(r, "order_id"))
	if err != nil || o.ProjectID != proj.ID {
		httputil.WriteErr(w, http.StatusNotFound, "order not found")
		return
	}
	httputil.WriteJSON(w, http.StatusOK, h.formatOrderResponse(r.Context(), proj, o))
}

func (h *Handler) getCheckoutState(w http.ResponseWriter, r *http.Request) {
	state, err := h.buildCheckoutState(r.Context(), chi.URLParam(r, "checkout_token"))
	if err != nil {
		handleDomainError(w, err)
		return
	}
	httputil.WriteJSON(w, http.StatusOK, state)
}

func (h *Handler) acquireSSE(remoteAddr string) (string, bool) {
	ip := remoteAddr
	if host, _, err := net.SplitHostPort(remoteAddr); err == nil {
		ip = host
	}
	h.sseMu.Lock()
	defer h.sseMu.Unlock()
	if h.ssePerIP[ip] >= maxSSEPerIP {
		return "", false
	}
	h.ssePerIP[ip]++
	return ip, true
}

func (h *Handler) releaseSSE(ip string) {
	h.sseMu.Lock()
	defer h.sseMu.Unlock()
	if h.ssePerIP[ip] <= 1 {
		delete(h.ssePerIP, ip)
	} else {
		h.ssePerIP[ip]--
	}
}

// streamCheckoutEvents uses OrderHub pub/sub for ~0 DB queries while idle (>1000x DB load reduction).
func (h *Handler) streamCheckoutEvents(w http.ResponseWriter, r *http.Request) {
	token := chi.URLParam(r, "checkout_token")
	flusher, ok := w.(http.Flusher)
	if !ok {
		httputil.WriteErr(w, http.StatusInternalServerError, "streaming unsupported")
		return
	}

	// Subscribe BEFORE reading initial state so transitions occurring between snapshot and stream start are never lost.
	updates, unsub := h.hub.Subscribe(token)
	defer unsub()

	// Validate checkout token BEFORE writing 200 text/event-stream headers.
	initialState, err := h.buildCheckoutState(r.Context(), token)
	if err != nil {
		handleDomainError(w, err)
		return
	}

	ip, allowed := h.acquireSSE(r.RemoteAddr)
	if !allowed {
		httputil.WriteErr(w, http.StatusTooManyRequests, "too many concurrent checkout streams")
		return
	}
	defer h.releaseSSE(ip)

	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")
	w.Header().Set("X-Accel-Buffering", "no")

	sendState := func(state map[string]any) bool {
		raw, _ := json.Marshal(state)
		_, _ = fmt.Fprintf(w, "data: %s\n\n", raw)
		flusher.Flush()
		st, _ := state["status"].(string)
		return st == string(domain.OrderStatusPaid) || st == string(domain.OrderStatusOverpaid) ||
			st == string(domain.OrderStatusExpired) || st == string(domain.OrderStatusCancelled)
	}

	if sendState(initialState) {
		return
	}

	heartbeat := time.NewTicker(sseHeartbeatFreq)
	defer heartbeat.Stop()

	// Fallback slow safety poll (only when no hub is wired, e.g. isolated unit tests).
	var fallback <-chan time.Time
	if h.hub == nil {
		ft := time.NewTicker(2 * time.Second)
		defer ft.Stop()
		fallback = ft.C
	}

	var hubDone <-chan struct{}
	if h.hub != nil {
		hubDone = h.hub.Done()
	}

	for {
		select {
		case <-r.Context().Done():
			return
		case <-hubDone:
			return
		case <-heartbeat.C:
			_, _ = fmt.Fprint(w, ": ping\n\n")
			flusher.Flush()
		case <-updates:
			state, err := h.buildCheckoutState(r.Context(), token)
			if err != nil {
				return
			}
			if sendState(state) {
				return
			}
		case <-fallback:
			state, err := h.buildCheckoutState(r.Context(), token)
			if err != nil {
				return
			}
			if sendState(state) {
				return
			}
		}
	}
}

func (h *Handler) selectCheckoutChannel(w http.ResponseWriter, r *http.Request) {
	token := chi.URLParam(r, "checkout_token")
	var req struct {
		Chain string `json:"chain"`
		Asset string `json:"asset"`
	}
	if err := httputil.DecodeJSON(w, r, &req, 16<<10); err != nil {
		httputil.WriteErr(w, http.StatusBadRequest, "invalid json body")
		return
	}
	if _, err := h.orders.SelectPaymentMethod(r.Context(), token, req.Chain, req.Asset); err != nil {
		handleDomainError(w, err)
		return
	}
	state, err := h.buildCheckoutState(r.Context(), token)
	if err != nil {
		handleDomainError(w, err)
		return
	}
	httputil.WriteJSON(w, http.StatusOK, state)
}

func (h *Handler) buildCheckoutState(ctx context.Context, token string) (map[string]any, error) {
	o, err := h.store.GetOrderByCheckoutToken(ctx, token)
	if err != nil {
		return nil, err
	}
	txs, _ := h.store.ListTransactionsByOrder(ctx, o.ID)
	confs, latestTxHash := 0, ""
	for _, ct := range txs {
		if !ct.IsReorged {
			confs, latestTxHash = ct.Confirmations, ct.TxHash
		}
	}
	remaining := max(int64(time.Until(o.ExpiresAt).Seconds()), 0)

	projectName := ""
	redirectURL := o.RedirectURL
	if security.ValidateHTTPURL(redirectURL) != nil {
		redirectURL = ""
	}
	if proj, pErr := h.store.GetProjectByID(ctx, o.TenantID, o.ProjectID); pErr == nil {
		projectName = proj.Name
		if redirectURL != "" && (o.Status == domain.OrderStatusPaid || o.Status == domain.OrderStatusOverpaid) {
			if epMeta, ok := security.ParseEasyPayMeta(o.MetadataJSON); ok && proj.EasyPayEnabled && proj.EasyPaySecretEnc != "" {
				if epSecret, decErr := security.DecryptAESGCM(h.masterKey, proj.EasyPaySecretEnc); decErr == nil {
					epType, epName, epMoney := epMeta.Type, epMeta.Name, epMeta.Money
					if epType == "" {
						epType = "usdt"
					}
					if epName == "" {
						epName = "Order"
					}
					if epMoney == "" {
						epMoney = o.FiatAmount.StringFixed(2)
					}
					params := url.Values{
						"pid": {proj.APIKey}, "trade_no": {o.ID}, "out_trade_no": {o.MerchantOrderID},
						"type": {epType}, "name": {epName}, "money": {epMoney}, "trade_status": {"TRADE_SUCCESS"},
					}
					if epMeta.Param != "" {
						params.Set("param", epMeta.Param)
					}
					if signed, signErr := security.BuildEasyPaySignedURL(redirectURL, params, string(epSecret)); signErr == nil {
						redirectURL = signed
					}
				}
			}
		}
	}

	var chainName, chainFamily, tokenStandard, contractAddr, explorerTxURL, explorerTokenURL string
	var decimals uint8 = 6
	var evmChainID uint64
	if o.Chain != "" && o.Asset != "" {
		if cm, tm, tErr := chain.GetToken(o.Chain, o.Asset); tErr == nil {
			chainName, chainFamily, tokenStandard = cm.Name, string(cm.Family), cm.TokenStandard
			contractAddr, decimals, evmChainID = tm.ContractAddress, tm.Decimals, cm.EVMChainID
			explorerTokenURL = cm.ExplorerTokenURL(tm.ContractAddress)
			if latestTxHash != "" && cm.ExplorerTxBaseURL != "" {
				explorerTxURL = cm.ExplorerTxBaseURL + latestTxHash
			}
		}
	}

	return map[string]any{
		"order_id": o.ID, "project_name": projectName, "status": string(o.Status),
		"fiat_currency": o.FiatCurrency, "fiat_amount": o.FiatAmount.String(),
		"chain": o.Chain, "chain_name": chainName, "chain_family": chainFamily,
		"token_standard": tokenStandard, "asset": o.Asset,
		"contract_address": contractAddr, "decimals": decimals, "evm_chain_id": evmChainID,
		"explorer_token_url": explorerTokenURL, "receive_address": o.ReceiveAddress,
		"expected_amount": o.ExpectedAmount.String(), "paid_amount": o.PaidAmount.String(),
		"confirmations": confs, "required_confirmations": o.RequiredConfirmations,
		"tx_hash": latestTxHash, "explorer_tx_url": explorerTxURL,
		"remaining_seconds": remaining, "expires_at": o.ExpiresAt,
		"redirect_url": redirectURL, "available_channels": h.listAvailableChannels(ctx, o.TenantID, o.ProjectID),
	}, nil
}

type checkoutChannel struct {
	Chain            string `json:"chain"`
	ChainName        string `json:"chain_name,omitempty"`
	TokenStandard    string `json:"token_standard,omitempty"`
	Asset            string `json:"asset"`
	ContractAddress  string `json:"contract_address,omitempty"`
	ExplorerTokenURL string `json:"explorer_token_url,omitempty"`
	Label            string `json:"label"`
}

func (h *Handler) listAvailableChannels(ctx context.Context, tenantID, projectID string) []checkoutChannel {
	wallets, err := h.store.ListWallets(ctx, tenantID)
	if err != nil {
		return []checkoutChannel{}
	}
	seen := make(map[string]struct{})
	out := make([]checkoutChannel, 0)
	for _, w := range wallets {
		if w.ProjectID != projectID || !w.IsEnabled {
			continue
		}
		if h.activeChainChecker != nil && !h.activeChainChecker(w.Chain) {
			continue
		}
		if h.orders != nil && h.orders.CheckChainAccess(ctx, tenantID, w.Chain) != nil {
			continue
		}
		key := w.Chain + ":" + w.Asset
		if _, dup := seen[key]; dup {
			continue
		}
		seen[key] = struct{}{}
		cm, tm, tErr := chain.GetToken(w.Chain, w.Asset)
		if tErr != nil || !cm.IsEnabled || !tm.IsEnabled {
			continue
		}
		label := fmt.Sprintf("%s (%s)", strings.ToUpper(w.Chain), tm.Symbol)
		if cm.Name != "" {
			label = fmt.Sprintf("%s (%s)", cm.Name, tm.Symbol)
		}
		out = append(out, checkoutChannel{
			Chain: w.Chain, ChainName: cm.Name, TokenStandard: cm.TokenStandard,
			Asset: tm.Symbol, ContractAddress: tm.ContractAddress,
			ExplorerTokenURL: cm.ExplorerTokenURL(tm.ContractAddress), Label: label,
		})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Chain == out[j].Chain {
			return out[i].Asset < out[j].Asset
		}
		return out[i].Chain < out[j].Chain
	})
	return out
}

func (h *Handler) resolveCheckoutBaseURL(ctx context.Context, proj *domain.Project) string {
	if h.checkoutBaseURLResolver != nil {
		if base := strings.TrimRight(strings.TrimSpace(h.checkoutBaseURLResolver(ctx, proj)), "/"); base != "" {
			return base
		}
	}
	return strings.TrimRight(h.appBaseURL, "/")
}

func (h *Handler) formatOrderResponse(ctx context.Context, proj *domain.Project, o *domain.Order) map[string]any {
	return map[string]any{
		"order_id": o.ID, "checkout_token": o.CheckoutToken,
		"checkout_url": h.resolveCheckoutBaseURL(ctx, proj) + "/checkout/" + o.CheckoutToken,
		"status": string(o.Status), "chain": o.Chain, "asset": o.Asset,
		"receive_address": o.ReceiveAddress, "expected_amount": o.ExpectedAmount.String(),
		"paid_amount": o.PaidAmount.String(), "expires_at": o.ExpiresAt,
	}
}

func handleDomainError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, domain.ErrNotFound):
		httputil.WriteErr(w, http.StatusNotFound, err.Error())
	case errors.Is(err, domain.ErrConflict), errors.Is(err, domain.ErrOptimisticLock):
		httputil.WriteErr(w, http.StatusConflict, err.Error())
	case errors.Is(err, domain.ErrQuotaExceeded):
		httputil.WriteErr(w, http.StatusTooManyRequests, err.Error())
	case errors.Is(err, domain.ErrTenantSuspended):
		httputil.WriteErr(w, http.StatusForbidden, err.Error())
	case errors.Is(err, domain.ErrInvalidInput), errors.Is(err, domain.ErrInvalidTransition), errors.Is(err, domain.ErrToleranceNotAllowed):
		httputil.WriteErr(w, http.StatusBadRequest, err.Error())
	case errors.Is(err, domain.ErrFingerprintExhausted):
		httputil.WriteErr(w, http.StatusServiceUnavailable, err.Error())
	default:
		httputil.WriteErr(w, http.StatusInternalServerError, "internal server error")
	}
}
