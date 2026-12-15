package order

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync/atomic"
	"time"

	"github.com/shopspring/decimal"

	"github.com/openpaygate/openpaygate/pkg/chain"
	"github.com/openpaygate/openpaygate/pkg/domain"
	"github.com/openpaygate/openpaygate/pkg/events"
	"github.com/openpaygate/openpaygate/pkg/security"
)

type CreateOrderInput struct {
	Project         *domain.Project
	MerchantOrderID string
	IdempotencyKey  string
	FiatCurrency    string
	FiatAmount      decimal.Decimal
	Chain           string // optional: empty means delayed selection on checkout
	Asset           string // optional
	RedirectURL     string
	NotifyURL       string
	MetadataJSON    string
}

type Service struct {
	store              domain.Store
	rates              domain.RateProvider
	locker             domain.Locker
	quota              domain.QuotaGuard
	webhookAllowHTTP   bool
	activeChainChecker func(chainID string) bool
	chainAccessChecker func(ctx context.Context, tenantID, chainID string) error
	onOrderActivated   func(chainID string)
	hub                *events.OrderHub
	walletSeq          atomic.Uint64
}

func NewService(store domain.Store, rates domain.RateProvider, locker domain.Locker, quota domain.QuotaGuard, webhookAllowHTTP bool) *Service {
	return &Service{
		store:            store,
		rates:            rates,
		locker:           locker,
		quota:            quota,
		webhookAllowHTTP: webhookAllowHTTP,
	}
}

func (s *Service) SetActiveChainChecker(fn func(chainID string) bool) { s.activeChainChecker = fn }
func (s *Service) SetChainAccessChecker(fn func(ctx context.Context, tenantID, chainID string) error) {
	s.chainAccessChecker = fn
}
func (s *Service) CheckChainAccess(ctx context.Context, tenantID, chainID string) error {
	if s.chainAccessChecker == nil {
		return nil
	}
	return s.chainAccessChecker(ctx, tenantID, chainID)
}
func (s *Service) SetOrderActivatedHandler(fn func(chainID string)) { s.onOrderActivated = fn }
func (s *Service) SetOrderHub(hub *events.OrderHub)                 { s.hub = hub }

func (s *Service) CreateOrder(ctx context.Context, in CreateOrderInput) (*domain.Order, error) {
	merchantOrderID := strings.TrimSpace(in.MerchantOrderID)
	idempKey := strings.TrimSpace(in.IdempotencyKey)
	if in.Project == nil || merchantOrderID == "" {
		return nil, fmt.Errorf("%w: project and merchant_order_id are required", domain.ErrInvalidInput)
	}
	if in.FiatAmount.LessThanOrEqual(decimal.Zero) {
		return nil, fmt.Errorf("%w: fiat_amount must be positive", domain.ErrInvalidInput)
	}
	if in.NotifyURL != "" {
		if err := security.ValidateWebhookURL(in.NotifyURL, s.webhookAllowHTTP); err != nil {
			return nil, fmt.Errorf("%w: %v", domain.ErrInvalidInput, err)
		}
	}
	if err := security.ValidateHTTPURL(in.RedirectURL); err != nil {
		return nil, fmt.Errorf("%w: redirect_url must be a valid http(s) URL", domain.ErrInvalidInput)
	}
	// Normalized idempotency check MUST run before QuotaGuard so retries of existing orders are never blocked.
	if idempKey != "" {
		if existing, err := s.store.GetOrderByIdempotencyKey(ctx, in.Project.ID, idempKey); err == nil {
			return existing, nil
		}
	}

	// Resolve FX rate BEFORE acquiring the per-tenant creation lock so upstream HTTP latency never stalls concurrent orders.
	rateCtx := domain.WithTenantID(ctx, in.Project.TenantID)
	usdPerFiat, err := s.rates.GetUSDPerFiat(rateCtx, in.FiatCurrency)
	if err != nil {
		return nil, err
	}
	baseUSD := in.FiatAmount.Mul(usdPerFiat).Round(2)
	if baseUSD.LessThanOrEqual(decimal.Zero) {
		return nil, fmt.Errorf("%w: converted USD amount must be at least 0.01", domain.ErrInvalidInput)
	}

	if s.quota != nil {
		// Serialize quota check + order persistence per tenant to prevent concurrent bursts
		// from bypassing ConcurrentUnpaidLimit / MonthlyPaidOrdersLimit via TOCTOU.
		if s.locker != nil {
			unlock, lErr := s.locker.Acquire(ctx, "tenant_create:"+in.Project.TenantID, 10*time.Second)
			if lErr != nil {
				return nil, lErr
			}
			defer unlock()
			// Re-check idempotency inside lock in case a concurrent duplicate just committed.
			if idempKey != "" {
				if existing, err := s.store.GetOrderByIdempotencyKey(ctx, in.Project.ID, idempKey); err == nil {
					return existing, nil
				}
			}
		}
		if err := s.quota.AllowCreateOrder(ctx, in.Project.TenantID); err != nil {
			return nil, err
		}
	}

	now := time.Now().UTC()
	ttl := time.Duration(in.Project.OrderTTLSeconds) * time.Second
	if ttl <= 0 {
		ttl = 30 * time.Minute
	}
	grace := time.Duration(in.Project.GracePeriodSeconds) * time.Second
	if grace <= 0 {
		grace = 30 * time.Minute
	}

	ordIDHex, err := security.RandomHex(10)
	if err != nil {
		return nil, err
	}
	tokenHex, err := security.RandomHex(16)
	if err != nil {
		return nil, err
	}

	o := &domain.Order{
		ID:              "ord_" + ordIDHex,
		TenantID:        in.Project.TenantID,
		ProjectID:       in.Project.ID,
		MerchantOrderID: merchantOrderID,
		IdempotencyKey:  idempKey,
		CheckoutToken:   "chk_" + tokenHex,
		FiatCurrency:    strings.ToUpper(strings.TrimSpace(in.FiatCurrency)),
		FiatAmount:      in.FiatAmount,
		LockedRate:      usdPerFiat,
		PaidAmount:      decimal.Zero,
		RedirectURL:     strings.TrimSpace(in.RedirectURL),
		NotifyURL:       strings.TrimSpace(in.NotifyURL),
		MetadataJSON:    in.MetadataJSON,
		Status:          domain.OrderStatusCreated,
		Version:         1,
		ExpiresAt:       now.Add(ttl),
		GraceUntil:      now.Add(ttl + grace),
		CreatedAt:       now,
		UpdatedAt:       now,
	}

	if strings.TrimSpace(in.Chain) == "" || strings.TrimSpace(in.Asset) == "" {
		if err := s.store.CreateOrder(ctx, o); err != nil {
			if errors.Is(err, domain.ErrConflict) && idempKey != "" {
				if existing, gErr := s.store.GetOrderByIdempotencyKey(ctx, in.Project.ID, idempKey); gErr == nil {
					return existing, nil
				}
			}
			return nil, err
		}
		return o, nil
	}

	if err := s.assignPaymentChannel(ctx, o, baseUSD, in.Chain, in.Asset, true); err != nil {
		if errors.Is(err, domain.ErrConflict) && idempKey != "" {
			if existing, gErr := s.store.GetOrderByIdempotencyKey(ctx, in.Project.ID, idempKey); gErr == nil {
				return existing, nil
			}
		}
		return nil, err
	}
	return o, nil
}

// SelectPaymentMethod assigns or switches (chain, asset) for an order in created/pending state.
func (s *Service) SelectPaymentMethod(ctx context.Context, checkoutToken, chainID, asset string) (*domain.Order, error) {
	o, err := s.store.GetOrderByCheckoutToken(ctx, checkoutToken)
	if err != nil {
		return nil, err
	}
	if o.Status != domain.OrderStatusCreated && o.Status != domain.OrderStatusPending {
		return nil, fmt.Errorf("%w: cannot select payment method in status %s", domain.ErrInvalidTransition, o.Status)
	}
	if time.Now().UTC().After(o.ExpiresAt) {
		return nil, fmt.Errorf("%w: order expired", domain.ErrInvalidTransition)
	}

	baseUSD := o.FiatAmount.Mul(o.LockedRate).Round(2)
	if err := s.assignPaymentChannel(ctx, o, baseUSD, chainID, asset, false); err != nil {
		return nil, err
	}
	s.hub.Publish(o.CheckoutToken)
	return o, nil
}

func (s *Service) assignPaymentChannel(ctx context.Context, o *domain.Order, baseUSD decimal.Decimal, chainID, asset string, isCreate bool) error {
	cm, tm, err := chain.GetToken(chainID, asset)
	if err != nil {
		return fmt.Errorf("%w: %v", domain.ErrInvalidInput, err)
	}
	if !cm.IsEnabled || !tm.IsEnabled {
		return fmt.Errorf("%w: %s %s is currently disabled", domain.ErrInvalidInput, cm.ID, tm.Symbol)
	}
	if tm.Decimals < 4 {
		return fmt.Errorf("%w: token %s decimals (%d) too small for 4-decimal fingerprint", domain.ErrInvalidInput, tm.Symbol, tm.Decimals)
	}
	if s.activeChainChecker != nil && !s.activeChainChecker(cm.ID) {
		return fmt.Errorf("%w: chain %s scanner is not enabled on this server", domain.ErrInvalidInput, cm.ID)
	}
	if s.chainAccessChecker != nil {
		if err := s.chainAccessChecker(ctx, o.TenantID, cm.ID); err != nil {
			return err
		}
	}

	wallets, err := s.store.ListEnabledWallets(ctx, o.ProjectID, cm.ID, tm.Symbol)
	if err != nil {
		return err
	}
	if len(wallets) == 0 {
		return fmt.Errorf("%w: no enabled wallet configured for %s %s", domain.ErrNotFound, cm.ID, tm.Symbol)
	}

	startIdx := int((s.walletSeq.Add(1) - 1) % uint64(len(wallets)))
	for offset := 0; offset < len(wallets); offset++ {
		w := wallets[(startIdx+offset)%len(wallets)]
		err := s.tryAssignWallet(ctx, o, baseUSD, cm, tm, w, isCreate)
		if err == nil {
			if s.onOrderActivated != nil {
				s.onOrderActivated(cm.ID)
			}
			return nil
		}
		if errors.Is(err, domain.ErrFingerprintExhausted) {
			continue
		}
		return err
	}
	return domain.ErrFingerprintExhausted
}

func (s *Service) tryAssignWallet(
	ctx context.Context,
	o *domain.Order,
	baseUSD decimal.Decimal,
	cm chain.ChainMeta,
	tm chain.TokenMeta,
	w *domain.WalletAddress,
	isCreate bool,
) error {
	// Normalize address BEFORE constructing the lock key to prevent EVM case-mismatch races.
	receiveAddr := w.Address
	if norm, normErr := chain.NormalizeAddress(cm.ID, w.Address); normErr == nil {
		receiveAddr = norm
	}

	lockKey := fmt.Sprintf("fp:%s:%s:%s", cm.ID, tm.Symbol, receiveAddr)
	release, err := s.locker.Acquire(ctx, lockKey, 10*time.Second)
	if err != nil {
		return err
	}
	defer release()

	for attempt := 0; attempt < 5; attempt++ {
		if !isCreate && time.Now().UTC().After(o.ExpiresAt) {
			return fmt.Errorf("%w: order expired", domain.ErrInvalidTransition)
		}
		activeAmounts, err := s.store.ListActiveExpectedAmounts(ctx, cm.ID, tm.Symbol, receiveAddr)
		if err != nil {
			return err
		}
		expected, err := AllocateFingerprint(baseUSD, activeAmounts)
		if err != nil {
			return err
		}

		o.Chain = cm.ID
		o.Asset = tm.Symbol
		o.ReceiveAddress = receiveAddr
		o.ExpectedAmount = expected
		o.RequiredConfirmations = cm.RequiredConfirmations

		if err := o.Transition(domain.OrderStatusPending, time.Now().UTC()); err != nil {
			return err
		}

		if isCreate {
			err = s.store.CreateOrder(ctx, o)
		} else {
			err = s.store.UpdateOrderWithVersion(ctx, o)
		}
		if err == nil {
			return nil
		}
		if !errors.Is(err, domain.ErrConflict) {
			return err
		}
		// Distinguish idempotency / merchant_order_id conflict from fingerprint collision.
		if isCreate {
			if o.IdempotencyKey != "" {
				if _, gErr := s.store.GetOrderByIdempotencyKey(ctx, o.ProjectID, o.IdempotencyKey); gErr == nil {
					return domain.ErrConflict
				}
			}
			if _, gErr := s.store.GetOrderByMerchantOrderID(ctx, o.ProjectID, o.MerchantOrderID); gErr == nil {
				return domain.ErrConflict
			}
		}
	}
	return domain.ErrFingerprintExhausted
}
