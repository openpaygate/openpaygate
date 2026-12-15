package easypay

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"net/http"
	"strings"

	"github.com/go-chi/chi/v5"
	"github.com/shopspring/decimal"

	"github.com/openpaygate/openpaygate/pkg/domain"
	"github.com/openpaygate/openpaygate/pkg/order"
	"github.com/openpaygate/openpaygate/pkg/security"
)

type Handler struct {
	store                   domain.Store
	orders                  *order.Service
	masterKey               []byte
	appBaseURL              string
	tenantStatusChecker     func(ctx context.Context, tenantID string) error
	checkoutBaseURLResolver func(ctx context.Context, proj *domain.Project) string
}

func NewHandler(store domain.Store, orders *order.Service, masterKey []byte, appBaseURL string) *Handler {
	return &Handler{
		store:      store,
		orders:     orders,
		masterKey:  masterKey,
		appBaseURL: appBaseURL,
	}
}

func (h *Handler) SetTenantStatusChecker(fn func(ctx context.Context, tenantID string) error) {
	h.tenantStatusChecker = fn
}

func (h *Handler) SetCheckoutBaseURLResolver(fn func(ctx context.Context, proj *domain.Project) string) {
	h.checkoutBaseURLResolver = fn
}

func (h *Handler) resolveCheckoutBaseURL(ctx context.Context, proj *domain.Project) string {
	if h.checkoutBaseURLResolver != nil {
		if base := strings.TrimRight(strings.TrimSpace(h.checkoutBaseURLResolver(ctx, proj)), "/"); base != "" {
			return base
		}
	}
	return strings.TrimRight(h.appBaseURL, "/")
}

func (h *Handler) Routes() chi.Router {
	r := chi.NewRouter()
	r.Get("/submit.php", h.handleSubmit)
	r.Post("/submit.php", h.handleSubmit)
	r.Get("/mapi.php", h.handleMAPI)
	r.Post("/mapi.php", h.handleMAPI)
	return r
}

func (h *Handler) handleSubmit(w http.ResponseWriter, r *http.Request) {
	proj, o, errMsg, status := h.createFromEasyPay(r)
	if errMsg != "" {
		http.Error(w, errMsg, status)
		return
	}
	http.Redirect(w, r, h.resolveCheckoutBaseURL(r.Context(), proj)+"/checkout/"+o.CheckoutToken, http.StatusFound)
}

func (h *Handler) handleMAPI(w http.ResponseWriter, r *http.Request) {
	proj, o, errMsg, status := h.createFromEasyPay(r)
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	if errMsg != "" {
		w.WriteHeader(status)
		_ = json.NewEncoder(w).Encode(map[string]any{"code": -1, "msg": errMsg})
		return
	}
	_ = json.NewEncoder(w).Encode(map[string]any{
		"code":     1,
		"trade_no": o.ID,
		"payurl":   h.resolveCheckoutBaseURL(r.Context(), proj) + "/checkout/" + o.CheckoutToken,
	})
}

func (h *Handler) createFromEasyPay(r *http.Request) (*domain.Project, *domain.Order, string, int) {
	r.Body = http.MaxBytesReader(nil, r.Body, 64<<10)
	if err := r.ParseForm(); err != nil {
		return nil, nil, "invalid form parameters", http.StatusBadRequest
	}
	params := r.Form

	if st := strings.ToUpper(strings.TrimSpace(params.Get("sign_type"))); st != "" && st != "MD5" {
		return nil, nil, "unsupported sign_type", http.StatusBadRequest
	}

	pid := params.Get("pid")
	sign := strings.ToLower(params.Get("sign"))
	outTradeNo := params.Get("out_trade_no")
	moneyStr := params.Get("money")
	if pid == "" || sign == "" || outTradeNo == "" || moneyStr == "" {
		return nil, nil, "missing required easypay parameters", http.StatusBadRequest
	}

	proj, err := h.store.GetProjectByAPIKey(r.Context(), pid)
	if err != nil || !proj.EasyPayEnabled || proj.EasyPaySecretEnc == "" {
		return nil, nil, "easypay not enabled for this merchant", http.StatusForbidden
	}
	epSecret, err := security.DecryptAESGCM(h.masterKey, proj.EasyPaySecretEnc)
	if err != nil {
		return nil, nil, "secret error", http.StatusInternalServerError
	}

	expectedSign := security.ComputeEasyPayMD5(params, string(epSecret))
	if subtle.ConstantTimeCompare([]byte(expectedSign), []byte(sign)) != 1 {
		return nil, nil, "invalid md5 signature", http.StatusUnauthorized
	}

	if h.tenantStatusChecker != nil {
		if err := h.tenantStatusChecker(r.Context(), proj.TenantID); err != nil {
			return nil, nil, err.Error(), mapEasyPayDomainStatus(err)
		}
	}

	amt, err := decimal.NewFromString(moneyStr)
	if err != nil || amt.LessThanOrEqual(decimal.Zero) {
		return nil, nil, "invalid money amount", http.StatusBadRequest
	}

	fiatCurrency := params.Get("currency")
	if fiatCurrency == "" {
		fiatCurrency = "CNY"
	}

	// Optional chain/asset mapping from easypay `type` parameter
	epType := strings.TrimSpace(params.Get("type"))
	chainID, asset, explicitChain := mapEasyPayType(epType)
	// For generic `type=usdt` (no specific chain requested), degrade gracefully to hosted checkout
	// chain selection if the default chain is not permitted by the tenant's plan.
	if chainID != "" && !explicitChain && h.orders != nil {
		if err := h.orders.CheckChainAccess(r.Context(), proj.TenantID, chainID); err != nil {
			chainID, asset = "", ""
		}
	}

	metaBytes, _ := json.Marshal(security.EasyPayOrderMeta{
		Protocol: security.EasyPayProtocol,
		Type:     epType,
		Name:     strings.TrimSpace(params.Get("name")),
		Money:    strings.TrimSpace(moneyStr),
		Param:    strings.TrimSpace(params.Get("param")),
	})

	o, err := h.orders.CreateOrder(r.Context(), order.CreateOrderInput{
		Project:         proj,
		MerchantOrderID: outTradeNo,
		IdempotencyKey:  "ep:" + outTradeNo,
		FiatCurrency:    fiatCurrency,
		FiatAmount:      amt,
		Chain:           chainID,
		Asset:           asset,
		RedirectURL:     params.Get("return_url"),
		NotifyURL:       params.Get("notify_url"), // validated against SSRF inside order.Service
		MetadataJSON:    string(metaBytes),
	})
	canFallback := errors.Is(err, domain.ErrNotFound) || errors.Is(err, domain.ErrFingerprintExhausted) ||
		(!explicitChain && errors.Is(err, domain.ErrInvalidInput))
	if err != nil && chainID != "" && canFallback {
		// Fall back to delayed network selection when the mapped channel is unavailable or pool is exhausted.
		o, err = h.orders.CreateOrder(r.Context(), order.CreateOrderInput{
			Project:         proj,
			MerchantOrderID: outTradeNo,
			IdempotencyKey:  "ep:" + outTradeNo,
			FiatCurrency:    fiatCurrency,
			FiatAmount:      amt,
			Chain:           "",
			Asset:           "",
			RedirectURL:     params.Get("return_url"),
			NotifyURL:       params.Get("notify_url"),
			MetadataJSON:    string(metaBytes),
		})
	}
	if err != nil {
		return nil, nil, err.Error(), mapEasyPayDomainStatus(err)
	}
	return proj, o, "", http.StatusOK
}

func mapEasyPayDomainStatus(err error) int {
	switch {
	case errors.Is(err, domain.ErrQuotaExceeded):
		return http.StatusTooManyRequests
	case errors.Is(err, domain.ErrTenantSuspended):
		return http.StatusForbidden
	case errors.Is(err, domain.ErrConflict), errors.Is(err, domain.ErrOptimisticLock):
		return http.StatusConflict
	case errors.Is(err, domain.ErrNotFound):
		return http.StatusNotFound
	case errors.Is(err, domain.ErrFingerprintExhausted):
		return http.StatusServiceUnavailable
	default:
		return http.StatusBadRequest
	}
}

func mapEasyPayType(payType string) (string, string, bool) {
	switch strings.ToLower(strings.TrimSpace(payType)) {
	case "usdt":
		return "tron", "USDT", false
	case "usdt_trc20", "trc20":
		return "tron", "USDT", true
	case "usdt_bsc", "bep20":
		return "bsc", "USDT", true
	case "usdc_base":
		return "base", "USDC", true
	case "usdc_sol", "usdc_solana":
		return "solana", "USDC", true
	case "usdt_sol", "usdt_solana":
		return "solana", "USDT", true
	default:
		return "", "", false // let user select chain on hosted checkout
	}
}
