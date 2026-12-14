package scanner

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/shopspring/decimal"

	"github.com/openpaygate/openpaygate/pkg/domain"
)

type recordingRangeScanner struct {
	*fakeChainScanner
	mu     sync.Mutex
	ranges [][2]uint64
}

func (r *recordingRangeScanner) ScanBlockRange(_ context.Context, from, to uint64, _ []string) ([]domain.TransferEvent, error) {
	r.mu.Lock()
	r.ranges = append(r.ranges, [2]uint64{from, to})
	r.mu.Unlock()
	return nil, nil
}

func TestManager_ReorgLookbackAndSlidingOverlap(t *testing.T) {
	st := openTestSQLite(t)
	ctx := context.Background()
	now := time.Now().UTC()

	if err := st.CreateProject(ctx, &domain.Project{
		ID: "p1", TenantID: "default", Name: "Scan", APIKey: "pk_s", APISecretEnc: "enc",
		OrderTTLSeconds: 1800, GracePeriodSeconds: 1800, CreatedAt: now,
	}); err != nil {
		t.Fatalf("create project: %v", err)
	}
	if err := st.CreateOrder(ctx, &domain.Order{
		ID: "ord_1", TenantID: "default", ProjectID: "p1", MerchantOrderID: "M-1", CheckoutToken: "chk_1",
		FiatCurrency: "USD", FiatAmount: decimal.NewFromInt(10), LockedRate: decimal.NewFromInt(1),
		Chain: "base", Asset: "USDC", ReceiveAddress: "0x1111111111111111111111111111111111111111",
		ExpectedAmount: decimal.RequireFromString("10.0001"), PaidAmount: decimal.Zero,
		RequiredConfirmations: 20, Status: domain.OrderStatusPending, Version: 1,
		ExpiresAt: now.Add(30 * time.Minute), GraceUntil: now.Add(60 * time.Minute), CreatedAt: now, UpdatedAt: now,
	}); err != nil {
		t.Fatalf("create order: %v", err)
	}
	// Existing cursor at 200; base default ReorgLookbackBlocks = 30.
	if err := st.UpsertScannerCursor(ctx, "base", 200); err != nil {
		t.Fatalf("upsert cursor: %v", err)
	}

	sc := &recordingRangeScanner{fakeChainScanner: newFakeChainScanner("base", 205)}
	mgr := NewManager(st, noopTransferHandler{}, []domain.ChainScanner{sc}, 50*time.Millisecond)

	// 1. Cold start (needsLookback=true): must scan back by ReorgLookbackBlocks (201 - 30 = 171 .. 205).
	state := &workerState{needsLookback: true}
	mgr.scanOnce(ctx, sc, state)
	if len(sc.ranges) != 1 || sc.ranges[0][0] != 171 || sc.ranges[0][1] != 205 {
		t.Fatalf("expected cold-start lookback range [171, 205], got %+v", sc.ranges)
	}

	// 2. Subsequent active scan (tip advances to 210): must apply sliding overlap (206 - 4 = 202 .. 210).
	sc.latestBlock.Store(210)
	mgr.scanOnce(ctx, sc, state)
	if len(sc.ranges) != 2 || sc.ranges[1][0] != 202 || sc.ranges[1][1] != 210 {
		t.Fatalf("expected sliding overlap range [202, 210], got %+v", sc.ranges)
	}
}
