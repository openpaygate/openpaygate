package scanner

import (
	"context"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/shopspring/decimal"

	"github.com/openpaygate/openpaygate/internal/domain"
	"github.com/openpaygate/openpaygate/internal/store/sqlite"
)

type fakeChainScanner struct {
	chainID     string
	latestBlock atomic.Uint64
	getCalls    atomic.Int64
	scanCh      chan int64
}

func newFakeChainScanner(chainID string, initialBlock uint64) *fakeChainScanner {
	s := &fakeChainScanner{
		chainID: chainID,
		scanCh:  make(chan int64, 64),
	}
	s.latestBlock.Store(initialBlock)
	return s
}

func (f *fakeChainScanner) ChainID() string { return f.chainID }

func (f *fakeChainScanner) GetLatestBlock(_ context.Context) (uint64, error) {
	n := f.getCalls.Add(1)
	select {
	case f.scanCh <- n:
	default:
	}
	return f.latestBlock.Load(), nil
}

func (f *fakeChainScanner) ScanBlockRange(_ context.Context, _, _ uint64, _ []string) ([]domain.TransferEvent, error) {
	return nil, nil
}

func (f *fakeChainScanner) GetTxStatus(_ context.Context, _ string) (uint64, string, bool, error) {
	return 0, "", false, nil
}

type noopTransferHandler struct{}

func (noopTransferHandler) HandleTransferEvents(_ context.Context, _ string, _ uint64, _ []domain.TransferEvent) error {
	return nil
}

func (noopTransferHandler) AdvanceConfirmations(_ context.Context, _ string, _ uint64, _ domain.ChainScanner) error {
	return nil
}

func openTestSQLite(t *testing.T) *sqlite.Store {
	t.Helper()
	ctx := context.Background()
	st, err := sqlite.Open(ctx, filepath.Join(t.TempDir(), "scanner_test.db"))
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	if err := st.Migrate(ctx); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	return st
}

func TestManager_IdleBackoffAndNudgeWakeup(t *testing.T) {
	st := openTestSQLite(t)
	sc := newFakeChainScanner("base", 100)

	mgr := NewManager(st, noopTransferHandler{}, []domain.ChainScanner{sc}, 30*time.Millisecond)
	mgr.SetIdleInterval(500 * time.Millisecond)

	ctx, cancel := context.WithCancel(context.Background())
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		mgr.Run(ctx)
	}()
	t.Cleanup(func() {
		cancel()
		wg.Wait()
	})

	// Wait for the initial scan to initialize cursor and enter idle sleep.
	select {
	case <-sc.scanCh:
	case <-time.After(200 * time.Millisecond):
		t.Fatal("timed out waiting for initial scan")
	}

	// During idle sleep (500ms), no additional scan should trigger within 150ms.
	select {
	case n := <-sc.scanCh:
		t.Fatalf("expected idle backoff (500ms), but scan #%d fired early", n)
	case <-time.After(150 * time.Millisecond):
	}

	// NudgeChain must wake the idle worker immediately (well before the 500ms idle timer).
	nudgeStart := time.Now()
	mgr.NudgeChain("base")
	select {
	case <-sc.scanCh:
		if elapsed := time.Since(nudgeStart); elapsed > 150*time.Millisecond {
			t.Fatalf("NudgeChain wakeup too slow: %v", elapsed)
		}
	case <-time.After(150 * time.Millisecond):
		t.Fatal("timed out waiting for NudgeChain immediate wakeup")
	}
}

func TestManager_ActiveOrderWithSameTipStaysActive(t *testing.T) {
	st := openTestSQLite(t)
	ctx := context.Background()

	// Seed a project and an active pending order on "base".
	now := time.Now().UTC()
	if err := st.CreateProject(ctx, &domain.Project{
		ID:                 "proj_scan",
		TenantID:           "default",
		Name:               "Scan Shop",
		APIKey:             "pk_scan",
		APISecretEnc:       "enc",
		OrderTTLSeconds:    1800,
		GracePeriodSeconds: 1800,
		CreatedAt:          now,
	}); err != nil {
		t.Fatalf("create project: %v", err)
	}
	if err := st.CreateOrder(ctx, &domain.Order{
		ID:                    "ord_scan_1",
		TenantID:              "default",
		ProjectID:             "proj_scan",
		MerchantOrderID:       "M-1",
		CheckoutToken:         "chk_scan_1",
		FiatCurrency:          "USD",
		FiatAmount:            decimal.NewFromInt(10),
		LockedRate:            decimal.NewFromInt(1),
		Chain:                 "base",
		Asset:                 "USDC",
		ReceiveAddress:        "0x1111111111111111111111111111111111111111",
		ExpectedAmount:        decimal.RequireFromString("10.0001"),
		PaidAmount:            decimal.Zero,
		RequiredConfirmations: 20,
		Status:                domain.OrderStatusPending,
		Version:               1,
		ExpiresAt:             now.Add(30 * time.Minute),
		GraceUntil:            now.Add(60 * time.Minute),
		CreatedAt:             now,
		UpdatedAt:             now,
	}); err != nil {
		t.Fatalf("create order: %v", err)
	}
	if err := st.UpsertScannerCursor(ctx, "base", 100); err != nil {
		t.Fatalf("upsert cursor: %v", err)
	}

	sc := newFakeChainScanner("base", 100) // latest == cursor
	mgr := NewManager(st, noopTransferHandler{}, []domain.ChainScanner{sc}, 30*time.Millisecond)
	mgr.SetIdleInterval(500 * time.Millisecond)

	var lastTip uint64
	if active := mgr.scanOnce(ctx, sc, &lastTip); !active {
		t.Fatal("expected scanOnce to return active=true when watched order exists even if latest <= cursor")
	}
}

func TestManager_NudgeConcurrentWithReloadChain(t *testing.T) {
	st := openTestSQLite(t)
	sc1 := newFakeChainScanner("base", 100)
	mgr := NewManager(st, noopTransferHandler{}, []domain.ChainScanner{sc1}, 20*time.Millisecond)
	mgr.SetIdleInterval(200 * time.Millisecond)

	ctx, cancel := context.WithCancel(context.Background())
	var runWG sync.WaitGroup
	runWG.Add(1)
	go func() {
		defer runWG.Done()
		mgr.Run(ctx)
	}()
	t.Cleanup(func() {
		cancel()
		runWG.Wait()
	})

	// Hammer NudgeChain concurrently with ReloadChain to verify zero panics and zero races.
	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		for i := 0; i < 50; i++ {
			mgr.NudgeChain("base")
			time.Sleep(time.Millisecond)
		}
	}()
	go func() {
		defer wg.Done()
		for i := 0; i < 5; i++ {
			mgr.ReloadChain("base", newFakeChainScanner("base", uint64(101+i)))
		}
	}()
	wg.Wait()
}

func TestManager_SetIntervalsHotReload(t *testing.T) {
	st := openTestSQLite(t)
	sc := newFakeChainScanner("base", 100)

	// Start with a long interval so the worker enters a multi-second sleep after its first scan.
	mgr := NewManager(st, noopTransferHandler{}, []domain.ChainScanner{sc}, 2*time.Second)
	mgr.SetIntervals(2*time.Second, 2*time.Second)

	ctx, cancel := context.WithCancel(context.Background())
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		mgr.Run(ctx)
	}()
	t.Cleanup(func() {
		cancel()
		wg.Wait()
	})

	// Wait for initial scan.
	select {
	case <-sc.scanCh:
	case <-time.After(200 * time.Millisecond):
		t.Fatal("timed out waiting for initial scan")
	}

	// Hot-reload intervals down to 25ms / 35ms (and verify clamping when idle < active).
	mgr.SetIntervals(35*time.Millisecond, 10*time.Millisecond)
	active, idle := mgr.currentIntervals()
	if active != 35*time.Millisecond || idle != 35*time.Millisecond {
		t.Fatalf("expected clamped intervals 35ms/35ms, got %v/%v", active, idle)
	}

	// Worker must wake up immediately from its 2s sleep and complete at least 2 scans within 200ms.
	for i := 0; i < 2; i++ {
		select {
		case <-sc.scanCh:
		case <-time.After(200 * time.Millisecond):
			t.Fatalf("timed out waiting for scan #%d after SetIntervals hot-reload", i+1)
		}
	}
}
