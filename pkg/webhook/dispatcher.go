package webhook

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/openpaygate/openpaygate/pkg/domain"
	"github.com/openpaygate/openpaygate/pkg/metrics"
	"github.com/openpaygate/openpaygate/pkg/security"
)

var retrySchedule = []time.Duration{
	10 * time.Second,
	30 * time.Second,
	2 * time.Minute,
	10 * time.Minute,
	30 * time.Minute,
	1 * time.Hour,
}

const (
	webhookBatchSize   = 32
	webhookConcurrency = 16
)

// DeliveryPolicy decides whether a claimed webhook delivery should proceed.
// Returning allow=false with retryAfter > 0 defers delivery without consuming a retry attempt;
// returning allow=false with retryAfter <= 0 marks the delivery permanently failed.
type DeliveryPolicy func(ctx context.Context, item *domain.WebhookDelivery) (allow bool, retryAfter time.Duration, reason string)

// Option configures optional Dispatcher behavior.
type Option func(*Dispatcher)

// WithPerTenantConcurrency caps concurrent outbound webhook requests per tenant (0 = unlimited, CE default).
func WithPerTenantConcurrency(limit int) Option {
	return func(d *Dispatcher) {
		if limit < 0 {
			limit = 0
		}
		d.perTenantLimit = limit
	}
}

// WithDeliveryPolicy installs an optional pre-delivery policy hook (e.g. circuit breaker or tenant rate gate).
func WithDeliveryPolicy(policy DeliveryPolicy) Option {
	return func(d *Dispatcher) {
		d.deliveryPolicy = policy
	}
}

// WithTenantConcurrencyResolver dynamically resolves the per-tenant concurrency cap for a tenantID.
// Returning <= 0 falls back to the static perTenantLimit (0 = unlimited).
func WithTenantConcurrencyResolver(fn func(tenantID string) int) Option {
	return func(d *Dispatcher) {
		d.tenantConcurrencyResolver = fn
	}
}

type Dispatcher struct {
	store                     domain.Store
	masterKey                 []byte
	client                    *http.Client
	allowHTTP                 bool
	skipURLValidation         bool // test-only hook for httptest.NewServer loopback targets
	pollInterval              time.Duration
	nudgeCh                   chan struct{}
	perTenantLimit            int
	tenantConcurrencyResolver func(tenantID string) int
	deliveryPolicy            DeliveryPolicy

	demoInternalURL      string
	demoInternalReceiver func(req *http.Request) (int, []byte)
}

func (d *Dispatcher) SetDemoInternalReceiver(exactURL string, fn func(req *http.Request) (int, []byte)) {
	d.demoInternalURL = strings.TrimSpace(exactURL)
	d.demoInternalReceiver = fn
}

func (d *Dispatcher) isDemoInternalTarget(rawURL string) bool {
	if d.demoInternalURL == "" || d.demoInternalReceiver == nil {
		return false
	}
	return rawURL == d.demoInternalURL || strings.HasPrefix(rawURL, d.demoInternalURL+"?")
}

func NewDispatcher(store domain.Store, masterKey []byte, allowHTTP bool, opts ...Option) *Dispatcher {
	d := &Dispatcher{
		store:        store,
		masterKey:    masterKey,
		client:       security.NewSafeWebhookClient(5 * time.Second),
		allowHTTP:    allowHTTP,
		pollInterval: 3 * time.Second,
		nudgeCh:      make(chan struct{}, 1),
	}
	for _, opt := range opts {
		if opt != nil {
			opt(d)
		}
	}
	return d
}

func (d *Dispatcher) SetPerTenantConcurrency(limit int) {
	if limit < 0 {
		limit = 0
	}
	d.perTenantLimit = limit
}

func (d *Dispatcher) SetDeliveryPolicy(policy DeliveryPolicy) {
	d.deliveryPolicy = policy
}

func (d *Dispatcher) Nudge() {
	select {
	case d.nudgeCh <- struct{}{}:
	default:
	}
}

func (d *Dispatcher) Run(ctx context.Context) {
	ticker := time.NewTicker(d.pollInterval)
	defer ticker.Stop()

	for {
		// Drain due batches immediately (bounded per tick) so per-tenant fair caps don't stall bursts.
		for i := 0; i < 16 && ctx.Err() == nil; i++ {
			if d.processBatch(ctx) == 0 {
				break
			}
		}
		select {
		case <-ctx.Done():
			slog.Info("webhook dispatcher stopped cleanly")
			return
		case <-d.nudgeCh:
		case <-ticker.C:
		}
	}
}

func (d *Dispatcher) processBatch(ctx context.Context) int {
	due, err := d.store.ClaimDueWebhooks(ctx, time.Now().UTC(), 30*time.Second, webhookBatchSize)
	if err != nil {
		slog.Error("claim due webhooks failed", "err", err)
		return 0
	}
	if len(due) == 0 {
		return 0
	}

	sem := make(chan struct{}, webhookConcurrency)
	var tenantSems map[string]chan struct{}
	if d.perTenantLimit > 0 || d.tenantConcurrencyResolver != nil {
		tenantSems = make(map[string]chan struct{})
	}
	var wg sync.WaitGroup
	for _, item := range due {
		if ctx.Err() != nil {
			break
		}
		var tSem chan struct{}
		if tenantSems != nil {
			tid := item.TenantID
			tSem = tenantSems[tid]
			if tSem == nil {
				limit := d.perTenantLimit
				if d.tenantConcurrencyResolver != nil {
					if custom := d.tenantConcurrencyResolver(tid); custom > 0 {
						limit = custom
					}
				}
				if limit > 0 {
					tSem = make(chan struct{}, limit)
					tenantSems[tid] = tSem
				}
			}
		}
		wg.Add(1)
		go func(it *domain.WebhookDelivery, ts chan struct{}) {
			defer wg.Done()
			// Acquire per-tenant semaphore BEFORE global semaphore so a slow tenant
			// can never monopolize global worker slots and cause head-of-line blocking.
			if ts != nil {
				select {
				case ts <- struct{}{}:
					defer func() { <-ts }()
				case <-ctx.Done():
					return
				}
			}
			select {
			case sem <- struct{}{}:
				defer func() { <-sem }()
			case <-ctx.Done():
				return
			}
			d.deliverOne(ctx, it)
		}(item, tSem)
	}
	wg.Wait()
	return len(due)
}

func (d *Dispatcher) persistDelivery(ctx context.Context, item *domain.WebhookDelivery) {
	// Detach from worker cancel so a graceful SIGINT after HTTP 200 still commits delivery state.
	saveCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 3*time.Second)
	defer cancel()
	if err := d.store.UpdateWebhookDelivery(saveCtx, item); err != nil {
		slog.Error("update webhook delivery failed", "webhook_id", item.ID, "err", err)
	}
}

func (d *Dispatcher) deliverOne(ctx context.Context, item *domain.WebhookDelivery) {
	now := time.Now().UTC()
	item.AttemptCount++
	item.LockedUntil = nil

	if d.deliveryPolicy != nil {
		if allow, retryAfter, reason := d.deliveryPolicy(ctx, item); !allow {
			if retryAfter > 0 {
				item.AttemptCount--
				item.Status = domain.WebhookStatusPending
				item.NextRetryAt = now.Add(retryAfter)
				item.LastError = reason
				d.persistDelivery(ctx, item)
				return
			}
			if reason == "" {
				reason = "blocked by delivery policy"
			}
			d.markFailure(ctx, item, 0, reason, now, true)
			return
		}
	}

	if !d.skipURLValidation && !d.isDemoInternalTarget(item.TargetURL) {
		if err := security.ValidateWebhookURL(item.TargetURL, d.allowHTTP); err != nil {
			d.markFailure(ctx, item, 0, fmt.Sprintf("ssrf blocked: %v", err), now, true)
			return
		}
	}

	// Never silently downgrade to unsigned or wrong protocol on transient DB/decrypt errors.
	orderObj, err := d.store.GetOrderByID(ctx, item.TenantID, item.OrderID)
	if err != nil {
		d.markFailure(ctx, item, 0, fmt.Sprintf("load order failed: %v", err), now, errors.Is(err, domain.ErrNotFound))
		return
	}
	proj, err := d.store.GetProjectByID(ctx, orderObj.TenantID, orderObj.ProjectID)
	if err != nil {
		d.markFailure(ctx, item, 0, fmt.Sprintf("load project failed: %v", err), now, errors.Is(err, domain.ErrNotFound))
		return
	}

	if epMeta, ok := security.ParseEasyPayMeta(orderObj.MetadataJSON); ok {
		d.deliverEasyPay(ctx, item, orderObj, proj, epMeta, now)
		return
	}

	var secret []byte
	if proj.WebhookSecretEnc != "" {
		plain, err := security.DecryptAESGCM(d.masterKey, proj.WebhookSecretEnc)
		if err != nil {
			d.markFailure(ctx, item, 0, "failed to decrypt webhook secret", now, false)
			return
		}
		secret = plain
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, item.TargetURL, bytes.NewBufferString(item.Payload))
	if err != nil {
		d.markFailure(ctx, item, 0, err.Error(), now, true)
		return
	}
	ts := strconv.FormatInt(now.Unix(), 10)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Webhook-Id", item.ID)
	req.Header.Set("X-Webhook-Timestamp", ts)
	if len(secret) > 0 {
		req.Header.Set("X-Webhook-Signature", security.SignHMACSHA256(secret, []byte(ts+"."+item.Payload)))
	}

	status, _, err := d.executeRequest(req, item.TargetURL, false)
	if err != nil {
		d.markFailure(ctx, item, 0, err.Error(), now, false)
		return
	}
	item.LastHTTPStatus = &status
	if status >= 200 && status < 300 {
		d.markDelivered(ctx, item, "")
		return
	}
	d.markFailure(ctx, item, status, fmt.Sprintf("non-2xx status: %d", status), now, false)
}

func (d *Dispatcher) deliverEasyPay(ctx context.Context, item *domain.WebhookDelivery, o *domain.Order, proj *domain.Project, epMeta *security.EasyPayOrderMeta, now time.Time) {
	if item.EventType != "order.paid" && item.EventType != "order.overpaid" {
		d.markDelivered(ctx, item, fmt.Sprintf("skipped: easypay protocol only delivers paid/overpaid (got %s)", item.EventType))
		return
	}
	if !proj.EasyPayEnabled || proj.EasyPaySecretEnc == "" {
		d.markFailure(ctx, item, 0, "easypay not enabled or missing secret", now, true)
		return
	}
	epSecret, err := security.DecryptAESGCM(d.masterKey, proj.EasyPaySecretEnc)
	if err != nil {
		d.markFailure(ctx, item, 0, "failed to decrypt easypay secret", now, false)
		return
	}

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

	signedURL, err := security.BuildEasyPaySignedURL(item.TargetURL, params, string(epSecret))
	if err != nil {
		d.markFailure(ctx, item, 0, fmt.Sprintf("invalid easypay notify_url: %v", err), now, true)
		return
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, signedURL, nil)
	if err != nil {
		d.markFailure(ctx, item, 0, err.Error(), now, true)
		return
	}

	status, bodyBytes, err := d.executeRequest(req, item.TargetURL, true)
	if err != nil {
		d.markFailure(ctx, item, 0, err.Error(), now, false)
		return
	}
	bodyText := strings.ToLower(strings.TrimSpace(string(bodyBytes)))
	item.LastHTTPStatus = &status
	if status >= 200 && status < 300 && (bodyText == "success" || bodyText == "ok") {
		d.markDelivered(ctx, item, "")
		return
	}
	d.markFailure(ctx, item, status, fmt.Sprintf("easypay callback rejected: status=%d body=%q", status, bodyText), now, false)
}

func (d *Dispatcher) executeRequest(req *http.Request, targetURL string, readBody bool) (int, []byte, error) {
	if d.isDemoInternalTarget(targetURL) {
		status, body := d.demoInternalReceiver(req)
		return status, body, nil
	}
	resp, err := d.client.Do(req)
	if err != nil {
		return 0, nil, err
	}
	defer func() {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 16<<10))
		_ = resp.Body.Close()
	}()
	var body []byte
	if readBody {
		body, _ = io.ReadAll(io.LimitReader(resp.Body, 4096))
	}
	return resp.StatusCode, body, nil
}

func (d *Dispatcher) markDelivered(ctx context.Context, item *domain.WebhookDelivery, note string) {
	item.Status = domain.WebhookStatusDelivered
	item.LastError = note
	metrics.Default.IncCounter("openpaygate_webhook_deliveries_total", map[string]string{"status": "delivered"})
	d.persistDelivery(ctx, item)
}

func (d *Dispatcher) markFailure(ctx context.Context, item *domain.WebhookDelivery, httpStatus int, errMsg string, now time.Time, permanent bool) {
	if httpStatus > 0 {
		item.LastHTTPStatus = &httpStatus
	}
	item.LastError = errMsg
	if permanent || item.AttemptCount > len(retrySchedule) {
		item.Status = domain.WebhookStatusFailed
		metrics.Default.IncCounter("openpaygate_webhook_deliveries_total", map[string]string{"status": "failed"})
		slog.Warn("webhook delivery permanently failed",
			"tenant_id", item.TenantID, "webhook_id", item.ID, "order_id", item.OrderID,
			"http_status", httpStatus, "attempts", item.AttemptCount, "err", errMsg)
	} else {
		item.Status = domain.WebhookStatusPending
		item.NextRetryAt = now.Add(retrySchedule[item.AttemptCount-1])
		metrics.Default.IncCounter("openpaygate_webhook_deliveries_total", map[string]string{"status": "retry"})
	}
	d.persistDelivery(ctx, item)
}
