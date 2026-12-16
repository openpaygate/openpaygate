package admin

import (
	"bytes"
	"context"
	"encoding/csv"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/shopspring/decimal"

	"github.com/openpaygate/openpaygate/pkg/domain"
	"github.com/openpaygate/openpaygate/pkg/order"
	"github.com/openpaygate/openpaygate/pkg/rate"
	"github.com/openpaygate/openpaygate/pkg/settlement"
	"github.com/openpaygate/openpaygate/pkg/store/sqlite"
)

func TestExportOrdersCSVFiltersAndBOM(t *testing.T) {
	ctx := context.Background()
	st, err := sqlite.Open(ctx, filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	defer st.Close()
	if err := st.Migrate(ctx); err != nil {
		t.Fatalf("migrate sqlite: %v", err)
	}

	masterKey := bytes.Repeat([]byte{0x42}, 32)
	rp := rate.NewProvider()
	ordSvc := order.NewService(st, rp, order.NewMemoryLocker(), noopQuotaGuard{}, true)
	setSvc := settlement.NewService(st, nil)
	h := NewHandler(st, ordSvc, setSvc, masterKey, "http://localhost:8080", false, true)

	now := time.Now().UTC().Truncate(time.Second)
	for _, p := range []*domain.Project{
		{ID: "proj_a", TenantID: "default", Name: "Shop A", APIKey: "opg_live_a", APISecretEnc: "x", WebhookSecretEnc: "y", CreatedAt: now},
		{ID: "proj_b", TenantID: "default", Name: "Shop B", APIKey: "opg_live_b", APISecretEnc: "x", WebhookSecretEnc: "y", CreatedAt: now},
	} {
		if err := st.CreateProject(ctx, p); err != nil {
			t.Fatalf("create project: %v", err)
		}
	}

	paidAt := now
	orders := []*domain.Order{
		{
			ID: "ord_1", TenantID: "default", ProjectID: "proj_a", MerchantOrderID: "=CMD|test",
			CheckoutToken: "tok_1", FiatCurrency: "USD", FiatAmount: decimal.RequireFromString("10.00"),
			LockedRate: decimal.RequireFromString("1.0000"), Chain: "base", Asset: "USDC",
			ReceiveAddress: "0x1111111111111111111111111111111111111111",
			ExpectedAmount: decimal.RequireFromString("10.0123"), PaidAmount: decimal.RequireFromString("10.0123"),
			Status: domain.OrderStatusPaid, Version: 1, ExpiresAt: now.Add(time.Hour), GraceUntil: now.Add(2 * time.Hour),
			PaidAt: &paidAt, CreatedAt: now, UpdatedAt: now,
		},
		{
			ID: "ord_2", TenantID: "default", ProjectID: "proj_b", MerchantOrderID: "ORDER-B-1",
			CheckoutToken: "tok_2", FiatCurrency: "USD", FiatAmount: decimal.RequireFromString("25.00"),
			LockedRate: decimal.RequireFromString("1.0000"), Chain: "tron", Asset: "USDT",
			ReceiveAddress: "TLa2f6VPqDgRE67v1736s7bJ8Ray5wYjU7",
			ExpectedAmount: decimal.RequireFromString("25.0456"), PaidAmount: decimal.Zero,
			Status: domain.OrderStatusPending, Version: 1, ExpiresAt: now.Add(time.Hour), GraceUntil: now.Add(2 * time.Hour),
			CreatedAt: now, UpdatedAt: now,
		},
	}
	for _, o := range orders {
		if err := st.RunInTx(ctx, func(ctx context.Context, tx domain.TxStore) error {
			return tx.CreateOrder(ctx, o)
		}); err != nil {
			t.Fatalf("create order %s: %v", o.ID, err)
		}
	}

	req := httptest.NewRequest(http.MethodGet, "/admin/api/orders/export.csv?project_id=proj_a&status=paid", nil)
	rec := httptest.NewRecorder()
	h.exportOrdersCSV(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	raw := rec.Body.Bytes()
	if !bytes.HasPrefix(raw, []byte{0xEF, 0xBB, 0xBF}) {
		t.Fatalf("expected UTF-8 BOM prefix")
	}
	rows, err := csv.NewReader(bytes.NewReader(raw[3:])).ReadAll()
	if err != nil {
		t.Fatalf("parse csv: %v", err)
	}
	if len(rows) != 2 {
		t.Fatalf("expected header + 1 filtered row, got %d rows: %#v", len(rows), rows)
	}
	if rows[0][1] != "project_id" || rows[0][5] != "locked_rate" {
		t.Fatalf("unexpected csv header: %#v", rows[0])
	}
	if rows[1][0] != "ord_1" || rows[1][1] != "proj_a" {
		t.Fatalf("unexpected filtered row: %#v", rows[1])
	}
	if !strings.HasPrefix(rows[1][2], "'=") {
		t.Fatalf("expected CSV formula injection guard on merchant_order_id, got %q", rows[1][2])
	}
}
