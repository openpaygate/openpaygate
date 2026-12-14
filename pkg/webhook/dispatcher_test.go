package webhook

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/shopspring/decimal"

	"github.com/openpaygate/openpaygate/pkg/domain"
	"github.com/openpaygate/openpaygate/pkg/security"
	"github.com/openpaygate/openpaygate/pkg/store/sqlite"
)

func TestDispatcher_EasyPayGETCallback(t *testing.T) {
	ctx := context.Background()
	st, err := sqlite.Open(ctx, filepath.Join(t.TempDir(), "wh_ep.db"))
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	defer func() { _ = st.Close() }()
	if err := st.Migrate(ctx); err != nil {
		t.Fatalf("migrate: %v", err)
	}

	masterKey := bytes.Repeat([]byte{0x11}, 32)
	epSecret := "ep_secret_xyz"
	epEnc, _ := security.EncryptAESGCM(masterKey, []byte(epSecret))
	apiEnc, _ := security.EncryptAESGCM(masterKey, []byte("api_sec"))
	whEnc, _ := security.EncryptAESGCM(masterKey, []byte("wh_sec"))

	now := time.Now().UTC()
	proj := &domain.Project{
		ID:                 "proj_ep1",
		TenantID:           "default",
		Name:               "EasyPay Shop",
		APIKey:             "pk_ep1",
		APISecretEnc:       apiEnc,
		WebhookSecretEnc:   whEnc,
		EasyPayEnabled:     true,
		EasyPaySecretEnc:   epEnc,
		OrderTTLSeconds:    1800,
		GracePeriodSeconds: 1800,
		CreatedAt:          now,
	}
	if err := st.CreateProject(ctx, proj); err != nil {
		t.Fatalf("create project: %v", err)
	}

	var receivedMethod string
	var verifiedSign atomic.Bool
	merchantSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		receivedMethod = r.Method
		q := r.URL.Query()
		expected := security.ComputeEasyPayMD5(q, epSecret)
		if q.Get("sign") == expected && q.Get("trade_status") == "TRADE_SUCCESS" && q.Get("out_trade_no") == "EP-ORDER-1" {
			verifiedSign.Store(true)
			_, _ = w.Write([]byte("success"))
			return
		}
		w.WriteHeader(http.StatusBadRequest)
		_, _ = w.Write([]byte("fail"))
	}))
	defer merchantSrv.Close()

	metaBytes, _ := json.Marshal(security.EasyPayOrderMeta{
		Protocol: security.EasyPayProtocol,
		Type:     "usdt",
		Name:     "Annual VIP",
		Money:    "99.00",
	})
	ord := &domain.Order{
		ID:              "ord_ep1",
		TenantID:        "default",
		ProjectID:       proj.ID,
		MerchantOrderID: "EP-ORDER-1",
		CheckoutToken:   "chk_ep1",
		FiatCurrency:    "CNY",
		FiatAmount:      decimal.RequireFromString("99.00"),
		LockedRate:      decimal.RequireFromString("0.14"),
		ExpectedAmount:  decimal.RequireFromString("13.8612"),
		PaidAmount:      decimal.RequireFromString("13.8612"),
		NotifyURL:       merchantSrv.URL + "/ep/notify",
		MetadataJSON:    string(metaBytes),
		Status:          domain.OrderStatusPaid,
		Version:         1,
		ExpiresAt:       now.Add(30 * time.Minute),
		GraceUntil:      now.Add(60 * time.Minute),
		CreatedAt:       now,
		UpdatedAt:       now,
	}
	if err := st.CreateOrder(ctx, ord); err != nil {
		t.Fatalf("create order: %v", err)
	}

	wh := &domain.WebhookDelivery{
		ID:          "wh_ep1",
		TenantID:    "default",
		OrderID:     ord.ID,
		EventType:   "order.paid",
		TargetURL:   ord.NotifyURL,
		Payload:     `{"event":"order.paid"}`,
		Status:      domain.WebhookStatusPending,
		NextRetryAt: now.Add(-time.Second),
		CreatedAt:   now,
	}
	if err := st.EnqueueWebhook(ctx, wh); err != nil {
		t.Fatalf("enqueue webhook: %v", err)
	}

	d := NewDispatcher(st, masterKey, true)
	// Bypass SSRF checks only in unit test against local httptest.Server
	d.skipURLValidation = true
	d.client = merchantSrv.Client()
	d.processBatch(ctx)

	if receivedMethod != http.MethodGet {
		t.Fatalf("expected GET for EasyPay callback, got %s", receivedMethod)
	}
	if !verifiedSign.Load() {
		t.Fatalf("expected valid MD5 signature and TRADE_SUCCESS")
	}

	got, err := st.GetWebhookDeliveryByID(ctx, wh.ID)
	if err != nil {
		t.Fatalf("get delivery: %v", err)
	}
	if got.Status != domain.WebhookStatusDelivered {
		t.Fatalf("expected delivered status, got %s (err=%s)", got.Status, got.LastError)
	}

	// Regression test: order.expired MUST NOT trigger EasyPay TRADE_SUCCESS callback!
	var expiredCallbackCount atomic.Int32
	expiredSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		expiredCallbackCount.Add(1)
		_, _ = w.Write([]byte("success"))
	}))
	defer expiredSrv.Close()

	whExp := &domain.WebhookDelivery{
		ID:          "wh_ep_expired",
		TenantID:    "default",
		OrderID:     ord.ID,
		EventType:   "order.expired",
		TargetURL:   expiredSrv.URL + "/ep/notify",
		Payload:     `{"event":"order.expired"}`,
		Status:      domain.WebhookStatusPending,
		NextRetryAt: now.Add(-time.Second),
		CreatedAt:   now,
	}
	if err := st.EnqueueWebhook(ctx, whExp); err != nil {
		t.Fatalf("enqueue expired webhook: %v", err)
	}
	d.client = expiredSrv.Client()
	d.processBatch(ctx)

	if expiredCallbackCount.Load() != 0 {
		t.Fatalf("CRITICAL: EasyPay merchant callback was called %d times for order.expired!", expiredCallbackCount.Load())
	}
}
