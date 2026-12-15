package settlement

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"github.com/shopspring/decimal"
	"golang.org/x/sync/errgroup"

	"github.com/openpaygate/openpaygate/pkg/chain"
	"github.com/openpaygate/openpaygate/pkg/domain"
	"github.com/openpaygate/openpaygate/pkg/events"
	"github.com/openpaygate/openpaygate/pkg/security"
)

type txEffects struct {
	enqueuedWebhook bool
	alerts          []domain.AlertEvent
	changedTokens   []string
}

type Service struct {
	store            domain.Store
	onWebhook        func()
	onAlert          func(ev domain.AlertEvent)
	onOrderSettledTx func(ctx context.Context, tx domain.TxStore, o *domain.Order, source domain.SettlementSource) error
	hub              *events.OrderHub
}

func NewService(store domain.Store, onWebhook func()) *Service {
	return &Service{store: store, onWebhook: onWebhook}
}

func (s *Service) SetAlertHandler(fn func(ev domain.AlertEvent)) { s.onAlert = fn }
func (s *Service) SetOnOrderSettledTx(fn func(ctx context.Context, tx domain.TxStore, o *domain.Order, source domain.SettlementSource) error) {
	s.onOrderSettledTx = fn
}
func (s *Service) SetOrderHub(hub *events.OrderHub) { s.hub = hub }

func isIsolatedBusinessError(err error) bool {
	return errors.Is(err, domain.ErrOptimisticLock) ||
		errors.Is(err, domain.ErrInvalidTransition) ||
		errors.Is(err, domain.ErrNotFound) ||
		errors.Is(err, domain.ErrConflict) ||
		errors.Is(err, domain.ErrInvalidInput) ||
		errors.Is(err, domain.ErrToleranceNotAllowed)
}

func (s *Service) emitAlert(ev domain.AlertEvent) {
	if s.onAlert != nil {
		s.onAlert(ev)
	}
}

func (s *Service) runTxWithEffects(ctx context.Context, fn func(ctx context.Context, tx domain.TxStore, fx *txEffects) error) error {
	var fx txEffects
	err := s.store.RunInTx(ctx, func(ctx context.Context, tx domain.TxStore) error {
		return fn(ctx, tx, &fx)
	})
	if err != nil {
		return err
	}
	if fx.enqueuedWebhook && s.onWebhook != nil {
		s.onWebhook()
	}
	if s.onAlert != nil {
		for _, a := range fx.alerts {
			s.onAlert(a)
		}
	}
	if s.hub != nil {
		for _, tok := range fx.changedTokens {
			s.hub.Publish(tok)
		}
	}
	return nil
}

// HandleTransferEvents ingests each transfer event in its own transaction so isolated business
// anomalies (e.g. optimistic lock, invalid transition, missing project) never stall the scanner cursor.
func (s *Service) HandleTransferEvents(ctx context.Context, chainID string, latestBlock uint64, evs []domain.TransferEvent) error {
	if len(evs) == 0 {
		return nil
	}
	now := time.Now().UTC()
	for _, ev := range evs {
		err := s.runTxWithEffects(ctx, func(ctx context.Context, tx domain.TxStore, fx *txEffects) error {
			return s.processEventInTx(ctx, tx, chainID, latestBlock, ev, now, fx)
		})
		if err == nil {
			continue
		}
		if isIsolatedBusinessError(err) {
			slog.Error("isolated settlement business error; skipping event to avoid cursor stall",
				"chain", chainID, "tx_hash", ev.TxHash, "log_index", ev.LogIndex, "err", err)
			s.emitAlert(domain.AlertEvent{
				EventType: "settlement.anomaly",
				Title:     "Settlement Event Isolated",
				Body:      fmt.Sprintf("Chain: %s | Tx: %s#%d\nError: %v", chainID, ev.TxHash, ev.LogIndex, err),
			})
			continue
		}
		slog.Error("systemic settlement error processing transfer event", "chain", chainID, "tx_hash", ev.TxHash, "err", err)
		return err
	}
	return nil
}

func (s *Service) processEventInTx(ctx context.Context, tx domain.TxStore, chainID string, latestBlock uint64, ev domain.TransferEvent, now time.Time, fx *txEffects) error {
	toAddr, err := chain.NormalizeAddress(chainID, ev.ToAddress)
	if err != nil {
		slog.Warn("skipping transfer event with invalid to_address", "chain", chainID, "tx_hash", ev.TxHash, "to", ev.ToAddress, "err", err)
		return nil
	}
	fromAddr := ev.FromAddress
	if normFrom, err := chain.NormalizeAddress(chainID, ev.FromAddress); err == nil {
		fromAddr = normFrom
	}
	amt, err := chain.ParseRawAmount(ev.AmountRaw, ev.Decimals)
	if err != nil || amt.LessThanOrEqual(decimal.Zero) {
		return nil
	}

	// P0-2 Double-Spend Defense: strictly short-circuit any already-recorded (chain, tx_hash, log_index)
	// before attempting order matching, preventing re-scans from re-binding spent txs to new orders
	// or re-emitting duplicate late_paid/orphan alerts.
	exists, err := tx.HasChainTransaction(ctx, chainID, ev.TxHash, ev.LogIndex)
	if err != nil {
		return err
	}
	if exists {
		return nil
	}

	confs := calcConfirmations(ev.BlockNumber, latestBlock)
	txIDHex, err := security.RandomHex(10)
	if err != nil {
		return err
	}

	o, err := tx.FindMatchingOrderForTransfer(ctx, chainID, ev.Asset, toAddr, amt, now)
	if errors.Is(err, domain.ErrNotFound) {
		w, wErr := tx.FindWalletByAddress(ctx, chainID, ev.Asset, toAddr)
		if wErr != nil {
			return nil
		}
		fx.alerts = append(fx.alerts, domain.AlertEvent{
			TenantID:  w.TenantID,
			ProjectID: w.ProjectID,
			EventType: "transfer.unmatched",
			Title:     "Unmatched / Orphan Transfer",
			Body:      fmt.Sprintf("Chain: %s | Asset: %s\nAmount: %s\nTo: %s\nTx: %s", chainID, ev.Asset, amt.String(), toAddr, ev.TxHash),
		})
		return tx.UpsertChainTransaction(ctx, &domain.ChainTransaction{
			ID: "tx_" + txIDHex, TenantID: w.TenantID, ProjectID: w.ProjectID,
			MatchStatus: domain.MatchStatusUnmatched, Chain: chainID, Asset: ev.Asset,
			TxHash: ev.TxHash, LogIndex: ev.LogIndex, BlockNumber: ev.BlockNumber, BlockHash: ev.BlockHash,
			FromAddress: fromAddr, ToAddress: toAddr, Amount: amt, Confirmations: confs, DetectedAt: now,
		})
	}
	if err != nil {
		return err
	}

	orderID := o.ID
	if err := tx.UpsertChainTransaction(ctx, &domain.ChainTransaction{
		ID: "tx_" + txIDHex, TenantID: o.TenantID, ProjectID: o.ProjectID, OrderID: &orderID,
		MatchStatus: domain.MatchStatusMatched, Chain: chainID, Asset: ev.Asset,
		TxHash: ev.TxHash, LogIndex: ev.LogIndex, BlockNumber: ev.BlockNumber, BlockHash: ev.BlockHash,
		FromAddress: fromAddr, ToAddress: toAddr, Amount: amt, Confirmations: confs, DetectedAt: now,
	}); err != nil {
		return err
	}

	// Late payment inside grace period: alert merchant via order.late_paid without auto-fulfilling.
	if o.Status == domain.OrderStatusExpired {
		if err := s.enqueueOrderWebhook(ctx, tx, o, nil, "order.late_paid", []string{ev.TxHash}, now); err != nil {
			return err
		}
		fx.enqueuedWebhook = true
		fx.alerts = append(fx.alerts, domain.AlertEvent{
			TenantID:  o.TenantID,
			ProjectID: o.ProjectID,
			OrderID:   o.ID,
			EventType: "order.late_paid",
			Title:     "Late Payment (Grace Period)",
			Body:      fmt.Sprintf("Order: %s (%s)\nAmount: %s %s on %s\nTx: %s", o.ID, o.MerchantOrderID, amt.String(), ev.Asset, chainID, ev.TxHash),
		})
		return nil
	}

	eventType, changed, err := s.recalculateOrderState(ctx, tx, o, now)
	if err != nil {
		return err
	}
	if changed {
		fx.changedTokens = append(fx.changedTokens, o.CheckoutToken)
	}
	if eventType != "" {
		fx.enqueuedWebhook = true
		if eventType == "order.paid" || eventType == "order.overpaid" {
			fx.alerts = append(fx.alerts, domain.AlertEvent{
				TenantID:  o.TenantID,
				ProjectID: o.ProjectID,
				OrderID:   o.ID,
				EventType: eventType,
				Title:     "Payment Confirmed",
				Body:      fmt.Sprintf("Order: %s (%s)\nPaid: %s %s on %s\nTx: %s", o.ID, o.MerchantOrderID, o.PaidAmount.String(), ev.Asset, chainID, ev.TxHash),
			})
		}
	}
	return nil
}

type txStatusResult struct {
	blkNum   uint64
	blkHash  string
	reverted bool
	err      error
}

// AdvanceConfirmations fans out GetTxStatus concurrently (deduplicated by txHash) and applies all
// confirmation/reorg updates in a single batched write transaction.
func (s *Service) AdvanceConfirmations(ctx context.Context, chainID string, latestBlock uint64, sc domain.ChainScanner) error {
	unconfirmed, err := s.store.ListUnconfirmedTransactions(ctx, chainID)
	if err != nil || len(unconfirmed) == 0 {
		return err
	}

	// Deduplicate RPC calls by txHash and execute with bounded concurrency (8 workers).
	uniqueHashes := make([]string, 0, len(unconfirmed))
	seen := make(map[string]struct{}, len(unconfirmed))
	for _, ct := range unconfirmed {
		if ct.OrderID == nil {
			continue
		}
		if _, ok := seen[ct.TxHash]; !ok {
			seen[ct.TxHash] = struct{}{}
			uniqueHashes = append(uniqueHashes, ct.TxHash)
		}
	}
	if len(uniqueHashes) == 0 {
		return nil
	}

	results := make(map[string]txStatusResult, len(uniqueHashes))
	var resMu sync.Mutex
	eg, egCtx := errgroup.WithContext(ctx)
	eg.SetLimit(8)
	for _, h := range uniqueHashes {
		txHash := h
		eg.Go(func() error {
			blkNum, blkHash, reverted, rpcErr := sc.GetTxStatus(egCtx, txHash)
			resMu.Lock()
			results[txHash] = txStatusResult{blkNum: blkNum, blkHash: blkHash, reverted: reverted, err: rpcErr}
			resMu.Unlock()
			return nil
		})
	}
	_ = eg.Wait()

	const missingReceiptReorgGraceBlocks uint64 = 3
	now := time.Now().UTC()
	for _, ct := range unconfirmed {
		if ct.OrderID == nil {
			continue
		}
		res, ok := results[ct.TxHash]
		if !ok {
			continue
		}
		missingAfterGrace := false
		if res.err != nil {
			if errors.Is(res.err, domain.ErrNotFound) {
				if latestBlock <= ct.BlockNumber+missingReceiptReorgGraceBlocks {
					slog.Warn("tx receipt temporarily not found; retrying next tick",
						"chain", chainID, "tx_hash", ct.TxHash, "tx_block", ct.BlockNumber, "latest_block", latestBlock)
					continue
				}
				missingAfterGrace = true
			} else {
				slog.Warn("check tx status failed", "chain", chainID, "tx_hash", ct.TxHash, "err", res.err)
				continue
			}
		}

		err := s.runTxWithEffects(ctx, func(ctx context.Context, tx domain.TxStore, fx *txEffects) error {
			oldBlkNum := ct.BlockNumber
			oldBlkHash := ct.BlockHash
			oldConfs := ct.Confirmations
			oldReorged := ct.IsReorged

			isReorged := missingAfterGrace || res.reverted || res.blkNum == 0
			if isReorged {
				slog.Warn("chain reorg or revert detected; rolling back tx",
					"chain", chainID, "tenant_id", ct.TenantID, "order_id", *ct.OrderID,
					"tx_hash", ct.TxHash, "reverted", res.reverted, "missing_after_grace", missingAfterGrace)
				ct.IsReorged = true
				ct.Confirmations = 0
				fx.alerts = append(fx.alerts, domain.AlertEvent{
					TenantID:  ct.TenantID,
					ProjectID: ct.ProjectID,
					OrderID:   *ct.OrderID,
					EventType: "chain.reorg",
					Title:     "Chain Reorg Detected",
					Body:      fmt.Sprintf("Order: %s\nChain: %s | Asset: %s\nAmount: %s\nReorged Tx: %s", *ct.OrderID, chainID, ct.Asset, ct.Amount.String(), ct.TxHash),
				})
			} else {
				if res.blkHash != "" && ct.BlockHash != "" && res.blkHash != ct.BlockHash {
					slog.Warn("shallow chain reorg detected; tx re-included in new canonical block",
						"chain", chainID, "tenant_id", ct.TenantID, "order_id", *ct.OrderID,
						"tx_hash", ct.TxHash, "old_block", ct.BlockNumber, "new_block", res.blkNum,
						"old_hash", ct.BlockHash, "new_hash", res.blkHash)
				}
				newConfs := calcConfirmations(res.blkNum, latestBlock)
				if ct.BlockNumber == res.blkNum && ct.Confirmations == newConfs && (res.blkHash == "" || ct.BlockHash == res.blkHash) {
					// Nothing changed for this tx; still check if order needs state catch-up if already met confs.
					if newConfs < 1 {
						return nil
					}
				}
				ct.BlockNumber = res.blkNum
				if res.blkHash != "" {
					ct.BlockHash = res.blkHash
				}
				ct.Confirmations = newConfs
			}

			txUpdated := ct.BlockNumber != oldBlkNum || ct.BlockHash != oldBlkHash || ct.Confirmations != oldConfs || ct.IsReorged != oldReorged
			if err := tx.UpsertChainTransaction(ctx, ct); err != nil {
				return err
			}
			o, err := tx.GetOrderByID(ctx, ct.TenantID, *ct.OrderID)
			if err != nil {
				return err
			}
			eventType, changed, err := s.recalculateOrderState(ctx, tx, o, now)
			if err != nil {
				return err
			}
			if changed || txUpdated {
				fx.changedTokens = append(fx.changedTokens, o.CheckoutToken)
			}
			if eventType != "" {
				fx.enqueuedWebhook = true
				if eventType == "order.paid" || eventType == "order.overpaid" {
					fx.alerts = append(fx.alerts, domain.AlertEvent{
						TenantID:  o.TenantID,
						ProjectID: o.ProjectID,
						OrderID:   o.ID,
						EventType: eventType,
						Title:     "Payment Confirmed",
						Body:      fmt.Sprintf("Order: %s (%s)\nPaid: %s %s on %s\nTx: %s", o.ID, o.MerchantOrderID, o.PaidAmount.String(), ct.Asset, chainID, ct.TxHash),
					})
				}
			}
			return nil
		})
		if err == nil {
			continue
		}
		if isIsolatedBusinessError(err) {
			slog.Error("isolated confirmation business error; continuing other orders",
				"chain", chainID, "tx_hash", ct.TxHash, "order_id", *ct.OrderID, "err", err)
			s.emitAlert(domain.AlertEvent{
				TenantID:  ct.TenantID,
				ProjectID: ct.ProjectID,
				OrderID:   *ct.OrderID,
				EventType: "settlement.anomaly",
				Title:     "Confirmation Advancement Isolated",
				Body:      fmt.Sprintf("Order: %s\nChain: %s | Tx: %s\nError: %v", *ct.OrderID, chainID, ct.TxHash, err),
			})
			continue
		}
		return err
	}
	return nil
}

// ManualBindOrphanTx binds an unmatched transaction to a compatible non-terminal order and marks it paid.
func (s *Service) ManualBindOrphanTx(ctx context.Context, tenantID, txID, orderID string) error {
	now := time.Now().UTC()
	return s.runTxWithEffects(ctx, func(ctx context.Context, tx domain.TxStore, fx *txEffects) error {
		ct, err := tx.GetChainTransactionByID(ctx, txID)
		if err != nil {
			return err
		}
		if ct.TenantID != tenantID || ct.MatchStatus != domain.MatchStatusUnmatched || ct.OrderID != nil || ct.IsReorged {
			return domain.ErrConflict
		}
		o, err := tx.GetOrderByID(ctx, tenantID, orderID)
		if err != nil {
			return err
		}
		if o.IsTerminal() {
			return domain.ErrInvalidTransition
		}
		if o.Chain != "" && (o.Chain != ct.Chain || o.Asset != ct.Asset) {
			return fmt.Errorf("%w: transaction %s/%s does not match order %s/%s", domain.ErrInvalidInput, ct.Chain, ct.Asset, o.Chain, o.Asset)
		}
		if o.Chain == "" {
			o.Chain, o.Asset, o.ReceiveAddress = ct.Chain, ct.Asset, ct.ToAddress
		}

		ct.OrderID = &o.ID
		ct.MatchStatus = domain.MatchStatusManualBound
		if err := tx.UpsertChainTransaction(ctx, ct); err != nil {
			return err
		}

		o.PaidAmount = o.PaidAmount.Add(ct.Amount)
		if err := stepToPaid(o, now); err != nil {
			return err
		}
		if err := tx.UpdateOrderWithVersion(ctx, o); err != nil {
			return err
		}
		if err := s.enqueueOrderWebhook(ctx, tx, o, nil, "order.paid", []string{ct.TxHash}, now); err != nil {
			return err
		}
		if s.onOrderSettledTx != nil {
			if err := s.onOrderSettledTx(ctx, tx, o, domain.SettlementSourceManualBind); err != nil {
				return err
			}
		}
		fx.enqueuedWebhook = true
		fx.changedTokens = append(fx.changedTokens, o.CheckoutToken)
		return nil
	})
}

// CancelOrder manually cancels an unpaid (created or pending) order and enqueues an order.cancelled webhook.
func (s *Service) CancelOrder(ctx context.Context, tenantID, orderID string) error {
	now := time.Now().UTC()
	return s.runTxWithEffects(ctx, func(ctx context.Context, tx domain.TxStore, fx *txEffects) error {
		o, err := tx.GetOrderByID(ctx, tenantID, orderID)
		if err != nil {
			return err
		}
		if err := o.Transition(domain.OrderStatusCancelled, now); err != nil {
			return err
		}
		if err := tx.UpdateOrderWithVersion(ctx, o); err != nil {
			return err
		}
		if err := s.enqueueOrderWebhook(ctx, tx, o, nil, "order.cancelled", nil, now); err != nil {
			return err
		}
		fx.enqueuedWebhook = true
		fx.changedTokens = append(fx.changedTokens, o.CheckoutToken)
		return nil
	})
}

// ManualMarkPaid manually marks a non-terminal order as paid and enqueues an order.paid webhook atomically.
func (s *Service) ManualMarkPaid(ctx context.Context, tenantID, orderID string) error {
	now := time.Now().UTC()
	return s.runTxWithEffects(ctx, func(ctx context.Context, tx domain.TxStore, fx *txEffects) error {
		o, err := tx.GetOrderByID(ctx, tenantID, orderID)
		if err != nil {
			return err
		}
		if o.IsTerminal() {
			return domain.ErrInvalidTransition
		}
		if o.PaidAmount.IsZero() && o.ExpectedAmount.GreaterThan(decimal.Zero) {
			o.PaidAmount = o.ExpectedAmount
		}
		if err := stepToPaid(o, now); err != nil {
			return err
		}
		if err := tx.UpdateOrderWithVersion(ctx, o); err != nil {
			return err
		}
		txs, err := tx.ListTransactionsByOrder(ctx, o.ID)
		if err != nil {
			return err
		}
		var hashes []string
		for _, ct := range txs {
			if !ct.IsReorged {
				hashes = append(hashes, ct.TxHash)
			}
		}
		if err := s.enqueueOrderWebhook(ctx, tx, o, nil, "order.paid", hashes, now); err != nil {
			return err
		}
		if s.onOrderSettledTx != nil {
			if err := s.onOrderSettledTx(ctx, tx, o, domain.SettlementSourceManualMarkPaid); err != nil {
				return err
			}
		}
		fx.enqueuedWebhook = true
		fx.changedTokens = append(fx.changedTokens, o.CheckoutToken)
		return nil
	})
}

func (s *Service) ExpireOrders(ctx context.Context) error {
	now := time.Now().UTC()
	return s.runTxWithEffects(ctx, func(ctx context.Context, tx domain.TxStore, fx *txEffects) error {
		expired, err := tx.ExpireOverdueOrders(ctx, now)
		if err != nil {
			return err
		}
		projCache := make(map[string]*domain.Project)
		for _, o := range expired {
			proj := projCache[o.ProjectID]
			if proj == nil {
				if p, pErr := tx.GetProjectByID(ctx, o.TenantID, o.ProjectID); pErr == nil {
					proj = p
					projCache[o.ProjectID] = p
				}
			}
			if err := s.enqueueOrderWebhook(ctx, tx, o, proj, "order.expired", nil, now); err != nil {
				return err
			}
			fx.enqueuedWebhook = true
			fx.changedTokens = append(fx.changedTokens, o.CheckoutToken)
		}
		return nil
	})
}

func stepToPaid(o *domain.Order, now time.Time) error {
	if o.Status == domain.OrderStatusCreated {
		if err := o.Transition(domain.OrderStatusPending, now); err != nil {
			return err
		}
	}
	if o.Status == domain.OrderStatusPending {
		if err := o.Transition(domain.OrderStatusDetected, now); err != nil {
			return err
		}
	}
	return o.Transition(domain.OrderStatusPaid, now)
}

func (s *Service) recalculateOrderState(ctx context.Context, tx domain.TxStore, o *domain.Order, now time.Time) (string, bool, error) {
	if o.IsTerminal() {
		return "", false, nil
	}
	txs, err := tx.ListTransactionsByOrder(ctx, o.ID)
	if err != nil {
		return "", false, err
	}

	validTotal := decimal.Zero
	minValidConfs := -1
	var validHashes []string
	for _, ct := range txs {
		if ct.IsReorged {
			continue
		}
		validTotal = validTotal.Add(ct.Amount)
		validHashes = append(validHashes, ct.TxHash)
		if minValidConfs == -1 || ct.Confirmations < minValidConfs {
			minValidConfs = ct.Confirmations
		}
	}

	prevStatus := o.Status
	prevPaid := o.PaidAmount
	o.PaidAmount = validTotal

	var (
		targetStatus domain.OrderStatus
		proj         *domain.Project
	)
	switch {
	case len(validHashes) == 0:
		targetStatus = domain.OrderStatusPending
	case minValidConfs < o.RequiredConfirmations:
		if prevStatus == domain.OrderStatusPending {
			targetStatus = domain.OrderStatusDetected
		} else {
			targetStatus = domain.OrderStatusConfirming
		}
	default:
		switch {
		case validTotal.Equal(o.ExpectedAmount):
			targetStatus = domain.OrderStatusPaid
		case validTotal.GreaterThan(o.ExpectedAmount):
			targetStatus = domain.OrderStatusOverpaid
		default:
			targetStatus = domain.OrderStatusUnderpaid
			if p, pErr := tx.GetProjectByID(ctx, o.TenantID, o.ProjectID); pErr == nil {
				proj = p
				if p.UnderpaidTolBps > 0 {
					bps := min(p.UnderpaidTolBps, 10000)
					minAcceptable := o.ExpectedAmount.Mul(decimal.NewFromInt(10000 - int64(bps))).Div(decimal.NewFromInt(10000))
					if validTotal.GreaterThanOrEqual(minAcceptable) {
						targetStatus = domain.OrderStatusPaid
					}
				}
			}
		}
	}

	if targetStatus == prevStatus && o.PaidAmount.Equal(prevPaid) {
		return "", false, nil
	}

	if targetStatus != prevStatus {
		if prevStatus == domain.OrderStatusPending && (targetStatus == domain.OrderStatusPaid || targetStatus == domain.OrderStatusOverpaid || targetStatus == domain.OrderStatusUnderpaid) {
			if err := o.Transition(domain.OrderStatusDetected, now); err != nil {
				return "", false, err
			}
		}
		if err := o.Transition(targetStatus, now); err != nil {
			return "", false, err
		}
	} else {
		o.UpdatedAt = now
	}

	if err := tx.UpdateOrderWithVersion(ctx, o); err != nil {
		return "", false, err
	}

	eventType := ""
	if targetStatus != prevStatus {
		switch targetStatus {
		case domain.OrderStatusDetected:
			eventType = "order.detected"
		case domain.OrderStatusPaid:
			eventType = "order.paid"
		case domain.OrderStatusOverpaid:
			eventType = "order.overpaid"
		case domain.OrderStatusUnderpaid:
			eventType = "order.underpaid"
		}
	}
	if eventType != "" {
		if err := s.enqueueOrderWebhook(ctx, tx, o, proj, eventType, validHashes, now); err != nil {
			return "", true, err
		}
	}
	if targetStatus != prevStatus && (targetStatus == domain.OrderStatusPaid || targetStatus == domain.OrderStatusOverpaid) && s.onOrderSettledTx != nil {
		if err := s.onOrderSettledTx(ctx, tx, o, domain.SettlementSourceOnchain); err != nil {
			return "", true, err
		}
	}
	return eventType, true, nil
}

type webhookEnvelope struct {
	Event     string           `json:"event"`
	Timestamp int64            `json:"timestamp"`
	Data      webhookOrderData `json:"data"`
}

type webhookOrderData struct {
	OrderID         string     `json:"order_id"`
	MerchantOrderID string     `json:"merchant_order_id"`
	Status          string     `json:"status"`
	Chain           string     `json:"chain"`
	Asset           string     `json:"asset"`
	ExpectedAmount  string     `json:"expected_amount"`
	PaidAmount      string     `json:"paid_amount"`
	TxHash          string     `json:"tx_hash"`
	TxHashes        []string   `json:"tx_hashes"`
	PaidAt          *time.Time `json:"paid_at"`
}

func (s *Service) enqueueOrderWebhook(ctx context.Context, tx domain.TxStore, o *domain.Order, proj *domain.Project, eventType string, txHashes []string, now time.Time) error {
	if _, isEasyPay := security.ParseEasyPayMeta(o.MetadataJSON); isEasyPay {
		if eventType != "order.paid" && eventType != "order.overpaid" {
			return nil
		}
	}
	if proj == nil {
		var err error
		proj, err = tx.GetProjectByID(ctx, o.TenantID, o.ProjectID)
		if err != nil {
			return err
		}
	}
	if !proj.AllowsWebhookEvent(eventType) {
		return nil
	}
	targetURL := o.NotifyURL
	if targetURL == "" {
		targetURL = proj.WebhookURL
	}
	if targetURL == "" {
		return nil
	}

	latestTxHash := ""
	if len(txHashes) > 0 {
		latestTxHash = txHashes[len(txHashes)-1]
	}
	raw, err := json.Marshal(webhookEnvelope{
		Event:     eventType,
		Timestamp: now.Unix(),
		Data: webhookOrderData{
			OrderID: o.ID, MerchantOrderID: o.MerchantOrderID, Status: string(o.Status),
			Chain: o.Chain, Asset: o.Asset, ExpectedAmount: o.ExpectedAmount.String(),
			PaidAmount: o.PaidAmount.String(), TxHash: latestTxHash, TxHashes: txHashes, PaidAt: o.PaidAt,
		},
	})
	if err != nil {
		return err
	}
	whIDHex, err := security.RandomHex(10)
	if err != nil {
		return err
	}
	return tx.EnqueueWebhook(ctx, &domain.WebhookDelivery{
		ID: "wh_" + whIDHex, TenantID: o.TenantID, OrderID: o.ID,
		EventType: eventType, TargetURL: targetURL, Payload: string(raw),
		Status: domain.WebhookStatusPending, NextRetryAt: now, CreatedAt: now,
	})
}

func calcConfirmations(txBlock, latestBlock uint64) int {
	if txBlock == 0 || latestBlock < txBlock {
		return 0
	}
	return int(latestBlock-txBlock) + 1
}
