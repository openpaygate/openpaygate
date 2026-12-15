package settlement_test

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/shopspring/decimal"

	"github.com/openpaygate/openpaygate/pkg/domain"
	"github.com/openpaygate/openpaygate/pkg/order"
	"github.com/openpaygate/openpaygate/pkg/scanner/mock"
	"github.com/openpaygate/openpaygate/pkg/settlement"
	"github.com/openpaygate/openpaygate/pkg/store/sqlite"
)

type noopQuotaGuard struct{}

func (noopQuotaGuard) AllowCreateOrder(_ context.Context, _ string) error { return nil }

type staticRate struct{}

func (staticRate) GetUSDPerFiat(_ context.Context, _ string) (decimal.Decimal, error) {
	return decimal.NewFromInt(1), nil
}

func TestSettlement_EndToEnd_ReorgAndOrphanBind(t *testing.T) {
	ctx := context.Background()
	st, err := sqlite.Open(ctx, filepath.Join(t.TempDir(), "e2e.db"))
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	defer func() { _ = st.Close() }()
	if err := st.Migrate(ctx); err != nil {
		t.Fatalf("migrate: %v", err)
	}

	now := time.Now().UTC()
	proj := &domain.Project{
		ID:                 "proj_e2e",
		TenantID:           "default",
		Name:               "E2E Shop",
		APIKey:             "pk_e2e",
		APISecretEnc:       "enc",
		WebhookURL:         "https://merchant.example.com/hook",
		OrderTTLSeconds:    1800,
		GracePeriodSeconds: 1800,
		CreatedAt:          now,
	}
	if err := st.CreateProject(ctx, proj); err != nil {
		t.Fatalf("create project: %v", err)
	}

	walletAddr := "0x1111111111111111111111111111111111111111"
	if err := st.CreateWalletAddress(ctx, &domain.WalletAddress{
		ID:        "wal_1",
		TenantID:  "default",
		ProjectID: proj.ID,
		Chain:     "base",
		Asset:     "USDC",
		Address:   walletAddr,
		Mode:      domain.AddressModeFingerprint,
		IsEnabled: true,
		CreatedAt: now,
	}); err != nil {
		t.Fatalf("create wallet: %v", err)
	}

	ordSvc := order.NewService(st, staticRate{}, order.NewMemoryLocker(), noopQuotaGuard{}, false)
	o, err := ordSvc.CreateOrder(ctx, order.CreateOrderInput{
		Project:         proj,
		MerchantOrderID: "E2E-001",
		IdempotencyKey:  "idem-e2e-1",
		FiatCurrency:    "USD",
		FiatAmount:      decimal.RequireFromString("10.00"),
		Chain:           "base",
		Asset:           "USDC",
	})
	if err != nil {
		t.Fatalf("create order: %v", err)
	}

	settleSvc := settlement.NewService(st, nil)
	sc := mock.NewScanner("base", 1000)

	// 1) Emit matching transfer at block 1001 -> order becomes detected (1 conf < 20)
	rawAmt := o.ExpectedAmount.Shift(6).IntPart()
	sc.AdvanceBlocks(1)
	sc.EmitTransfer(domain.TransferEvent{
		Chain:       "base",
		Asset:       "USDC",
		TxHash:      "0xtx_reorg_me",
		LogIndex:    0,
		BlockNumber: 1001,
		BlockHash:   "0xblk1001",
		FromAddress: "0x2222222222222222222222222222222222222222",
		ToAddress:   walletAddr,
		AmountRaw:   decimal.NewFromInt(rawAmt).String(),
		Decimals:    6,
	})
	evs, _ := sc.ScanBlockRange(ctx, 1001, 1001, []string{walletAddr})
	if err := settleSvc.HandleTransferEvents(ctx, "base", 1001, evs); err != nil {
		t.Fatalf("handle events: %v", err)
	}
	got, _ := st.GetOrderByID(ctx, "default", o.ID)
	if got.Status != domain.OrderStatusDetected {
		t.Fatalf("expected detected, got %s", got.Status)
	}

	// 2) Simulate Reorg -> order rolls back to pending!
	sc.SimulateReorg("0xtx_reorg_me")
	if err := settleSvc.AdvanceConfirmations(ctx, "base", 1005, sc); err != nil {
		t.Fatalf("advance confirmations: %v", err)
	}
	got, _ = st.GetOrderByID(ctx, "default", o.ID)
	if got.Status != domain.OrderStatusPending {
		t.Fatalf("expected rollback to pending after reorg, got %s", got.Status)
	}

	// 3) Emit valid transfer + advance 20 blocks -> order becomes paid + Outbox webhook queued!
	sc.AdvanceBlocks(5)
	sc.EmitTransfer(domain.TransferEvent{
		Chain:       "base",
		Asset:       "USDC",
		TxHash:      "0xtx_final",
		LogIndex:    0,
		BlockNumber: 1006,
		BlockHash:   "0xblk1006",
		FromAddress: "0x2222222222222222222222222222222222222222",
		ToAddress:   walletAddr,
		AmountRaw:   decimal.NewFromInt(rawAmt).String(),
		Decimals:    6,
	})
	evs2, _ := sc.ScanBlockRange(ctx, 1006, 1006, []string{walletAddr})
	if err := settleSvc.HandleTransferEvents(ctx, "base", 1006, evs2); err != nil {
		t.Fatalf("handle valid event: %v", err)
	}
	latest := sc.AdvanceBlocks(20)
	if err := settleSvc.AdvanceConfirmations(ctx, "base", latest, sc); err != nil {
		t.Fatalf("finalize confirmations: %v", err)
	}
	got, _ = st.GetOrderByID(ctx, "default", o.ID)
	if got.Status != domain.OrderStatusPaid {
		t.Fatalf("expected paid, got %s", got.Status)
	}

	// 4) Emit orphan transfer (wrong amount from exchange fee deduction) -> recorded as unmatched
	sc.EmitTransfer(domain.TransferEvent{
		Chain:       "base",
		Asset:       "USDC",
		TxHash:      "0xtx_orphan",
		LogIndex:    0,
		BlockNumber: latest,
		BlockHash:   "0xblk_orphan",
		FromAddress: "0x3333333333333333333333333333333333333333",
		ToAddress:   walletAddr,
		AmountRaw:   "9200000", // 9.20 USDC (mismatch)
		Decimals:    6,
	})
	evs3, _ := sc.ScanBlockRange(ctx, latest, latest, []string{walletAddr})
	if err := settleSvc.HandleTransferEvents(ctx, "base", latest, evs3); err != nil {
		t.Fatalf("handle orphan event: %v", err)
	}
	orphans, err := st.ListUnmatchedTransactions(ctx, "default", 10)
	if err != nil || len(orphans) != 1 {
		t.Fatalf("expected 1 orphan tx, got %d (err=%v)", len(orphans), err)
	}
}

func TestSettlement_HandleTransferEvents_PropagatesStoreError(t *testing.T) {
	ctx := context.Background()
	st, err := sqlite.Open(ctx, filepath.Join(t.TempDir(), "err.db"))
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	if err := st.Migrate(ctx); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	// Close DB to force store error on RunInTx
	_ = st.Close()

	settleSvc := settlement.NewService(st, nil)
	err = settleSvc.HandleTransferEvents(ctx, "base", 1001, []domain.TransferEvent{
		{
			Chain:       "base",
			Asset:       "USDC",
			TxHash:      "0xtx_db_fail",
			LogIndex:    0,
			BlockNumber: 1001,
			BlockHash:   "0xblk1001",
			FromAddress: "0x2222222222222222222222222222222222222222",
			ToAddress:   "0x1111111111111111111111111111111111111111",
			AmountRaw:   "10000000",
			Decimals:    6,
		},
	})
	if err == nil {
		t.Fatalf("expected store error to be propagated so scanner cursor does not advance, got nil")
	}
}

func TestSettlement_UnderpaidToleranceBps(t *testing.T) {
	ctx := context.Background()
	st, err := sqlite.Open(ctx, filepath.Join(t.TempDir(), "tol.db"))
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	defer func() { _ = st.Close() }()
	if err := st.Migrate(ctx); err != nil {
		t.Fatalf("migrate: %v", err)
	}

	now := time.Now().UTC()
	proj := &domain.Project{
		ID:                 "proj_tol",
		TenantID:           "default",
		Name:               "Tolerance Shop",
		APIKey:             "pk_tol",
		APISecretEnc:       "enc",
		UnderpaidTolBps:    100, // 1% tolerance
		OrderTTLSeconds:    1800,
		GracePeriodSeconds: 1800,
		CreatedAt:          now,
	}
	if err := st.CreateProject(ctx, proj); err != nil {
		t.Fatalf("create project: %v", err)
	}

	walletAddr := "0x1111111111111111111111111111111111111111"
	ord := &domain.Order{
		ID:                    "ord_tol_1",
		TenantID:              "default",
		ProjectID:             proj.ID,
		MerchantOrderID:       "TOL-001",
		CheckoutToken:         "chk_tol_1",
		FiatCurrency:          "USD",
		FiatAmount:            decimal.RequireFromString("100.00"),
		LockedRate:            decimal.NewFromInt(1),
		Chain:                 "base",
		Asset:                 "USDC",
		ReceiveAddress:        walletAddr,
		ExpectedAmount:        decimal.RequireFromString("100.0000"),
		PaidAmount:            decimal.Zero,
		RequiredConfirmations: 1,
		Status:                domain.OrderStatusDetected,
		Version:               1,
		ExpiresAt:             now.Add(30 * time.Minute),
		GraceUntil:            now.Add(60 * time.Minute),
		CreatedAt:             now,
		UpdatedAt:             now,
	}
	if err := st.CreateOrder(ctx, ord); err != nil {
		t.Fatalf("create order: %v", err)
	}

	// Record a tx with 99.50 USDC (0.5% underpaid, within 1% tolerance)
	if err := st.UpsertChainTransaction(ctx, &domain.ChainTransaction{
		ID:            "tx_tol_1",
		TenantID:      "default",
		ProjectID:     proj.ID,
		OrderID:       &ord.ID,
		MatchStatus:   domain.MatchStatusMatched,
		Chain:         "base",
		Asset:         "USDC",
		TxHash:        "0xtx_tol_1",
		LogIndex:      0,
		BlockNumber:   1001,
		BlockHash:     "0xblk_tol_1",
		FromAddress:   "0x2222222222222222222222222222222222222222",
		ToAddress:     walletAddr,
		Amount:        decimal.RequireFromString("99.50"),
		Confirmations: 0,
		DetectedAt:    now,
	}); err != nil {
		t.Fatalf("upsert tx: %v", err)
	}

	sc := mock.NewScanner("base", 1001)
	sc.EmitTransfer(domain.TransferEvent{
		Chain:       "base",
		Asset:       "USDC",
		TxHash:      "0xtx_tol_1",
		BlockNumber: 1001,
		BlockHash:   "0xblk_tol_1",
		ToAddress:   walletAddr,
		AmountRaw:   "99500000",
		Decimals:    6,
	})

	settleSvc := settlement.NewService(st, nil)
	if err := settleSvc.AdvanceConfirmations(ctx, "base", 1005, sc); err != nil {
		t.Fatalf("advance confirmations: %v", err)
	}

	got, err := st.GetOrderByID(ctx, "default", ord.ID)
	if err != nil {
		t.Fatalf("get order: %v", err)
	}
	if got.Status != domain.OrderStatusPaid {
		t.Fatalf("expected order to be paid within 1%% tolerance, got %s", got.Status)
	}
}

func TestSettlement_RescanDoesNotDoubleSpend(t *testing.T) {
	ctx := context.Background()
	st, err := sqlite.Open(ctx, ":memory:")
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	defer st.Close()
	if err := st.Migrate(ctx); err != nil {
		t.Fatalf("migrate: %v", err)
	}

	now := time.Now().UTC()
	proj := &domain.Project{
		ID: "proj_ds", TenantID: "default", Name: "DS Test",
		APIKey: "ak_ds", APISecretEnc: "enc", OrderTTLSeconds: 1800, GracePeriodSeconds: 1800, CreatedAt: now,
	}
	if err := st.CreateProject(ctx, proj); err != nil {
		t.Fatalf("create project: %v", err)
	}
	const walletAddr = "0x1111111111111111111111111111111111111111"
	if err := st.CreateWalletAddress(ctx, &domain.WalletAddress{
		ID: "wal_ds", TenantID: "default", ProjectID: proj.ID,
		Chain: "base", Asset: "USDC", Address: walletAddr, Mode: domain.AddressModeFingerprint,
		IsEnabled: true, CreatedAt: now,
	}); err != nil {
		t.Fatalf("create wallet: %v", err)
	}

	ordA := &domain.Order{
		ID: "ord_A", TenantID: "default", ProjectID: proj.ID, MerchantOrderID: "M-A", CheckoutToken: "chk_A",
		FiatCurrency: "USD", FiatAmount: decimal.RequireFromString("10.00"), LockedRate: decimal.NewFromInt(1),
		Chain: "base", Asset: "USDC", ReceiveAddress: walletAddr, ExpectedAmount: decimal.RequireFromString("10.0001"),
		PaidAmount: decimal.Zero, RequiredConfirmations: 1, Status: domain.OrderStatusPending, Version: 1,
		ExpiresAt: now.Add(30 * time.Minute), GraceUntil: now.Add(60 * time.Minute), CreatedAt: now, UpdatedAt: now,
	}
	if err := st.CreateOrder(ctx, ordA); err != nil {
		t.Fatalf("create ordA: %v", err)
	}

	ev := domain.TransferEvent{
		Chain: "base", Asset: "USDC", TxHash: "0xspent_tx_1", LogIndex: 0,
		BlockNumber: 1001, BlockHash: "0xblk1", FromAddress: "0x2222222222222222222222222222222222222222",
		ToAddress: walletAddr, AmountRaw: "10000100", Decimals: 6,
	}
	svc := settlement.NewService(st, nil)
	if err := svc.HandleTransferEvents(ctx, "base", 1005, []domain.TransferEvent{ev}); err != nil {
		t.Fatalf("handle first event: %v", err)
	}
	gotA, _ := st.GetOrderByID(ctx, "default", "ord_A")
	if gotA.Status != domain.OrderStatusPaid {
		t.Fatalf("expected ord_A paid, got %s", gotA.Status)
	}

	// Order B reuses the freed fingerprint 10.0001 on the same wallet.
	ordB := &domain.Order{
		ID: "ord_B", TenantID: "default", ProjectID: proj.ID, MerchantOrderID: "M-B", CheckoutToken: "chk_B",
		FiatCurrency: "USD", FiatAmount: decimal.RequireFromString("10.00"), LockedRate: decimal.NewFromInt(1),
		Chain: "base", Asset: "USDC", ReceiveAddress: walletAddr, ExpectedAmount: decimal.RequireFromString("10.0001"),
		PaidAmount: decimal.Zero, RequiredConfirmations: 1, Status: domain.OrderStatusPending, Version: 1,
		ExpiresAt: now.Add(30 * time.Minute), GraceUntil: now.Add(60 * time.Minute), CreatedAt: now.Add(time.Second), UpdatedAt: now.Add(time.Second),
	}
	if err := st.CreateOrder(ctx, ordB); err != nil {
		t.Fatalf("create ordB: %v", err)
	}

	// Re-scan the same block/event: ord_B MUST remain pending and MUST NOT steal ord_A's tx!
	if err := svc.HandleTransferEvents(ctx, "base", 1006, []domain.TransferEvent{ev}); err != nil {
		t.Fatalf("re-scan handle event: %v", err)
	}
	gotB, _ := st.GetOrderByID(ctx, "default", "ord_B")
	if gotB.Status != domain.OrderStatusPending {
		t.Fatalf("DOUBLE-SPEND BUG: re-scanned tx settled ord_B (status=%s)", gotB.Status)
	}
}

type flakyReceiptScanner struct {
	chainID string
	err     error
	blkNum  uint64
	blkHash string
}

func (f *flakyReceiptScanner) ChainID() string { return f.chainID }
func (f *flakyReceiptScanner) GetLatestBlock(context.Context) (uint64, error) {
	return f.blkNum, nil
}
func (f *flakyReceiptScanner) ScanBlockRange(context.Context, uint64, uint64, []string) ([]domain.TransferEvent, error) {
	return nil, nil
}
func (f *flakyReceiptScanner) GetTxStatus(context.Context, string) (uint64, string, bool, error) {
	if f.err != nil {
		return 0, "", false, f.err
	}
	return f.blkNum, f.blkHash, false, nil
}

func TestSettlement_TransientMissingReceipt_GraceWindow(t *testing.T) {
	ctx := context.Background()
	st, err := sqlite.Open(ctx, filepath.Join(t.TempDir(), "grace.db"))
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	defer func() { _ = st.Close() }()
	if err := st.Migrate(ctx); err != nil {
		t.Fatalf("migrate: %v", err)
	}

	now := time.Now().UTC()
	proj := &domain.Project{
		ID: "proj_grace", TenantID: "default", Name: "Grace", APIKey: "pk_grace", APISecretEnc: "enc",
		OrderTTLSeconds: 1800, GracePeriodSeconds: 1800, CreatedAt: now,
	}
	if err := st.CreateProject(ctx, proj); err != nil {
		t.Fatalf("create project: %v", err)
	}
	walletAddr := "0x3333333333333333333333333333333333333333"
	ord := &domain.Order{
		ID: "ord_grace", TenantID: "default", ProjectID: proj.ID, MerchantOrderID: "G-1", CheckoutToken: "chk_grace",
		FiatCurrency: "USD", FiatAmount: decimal.RequireFromString("10.00"), LockedRate: decimal.NewFromInt(1),
		Chain: "base", Asset: "USDC", ReceiveAddress: walletAddr, ExpectedAmount: decimal.RequireFromString("10.0001"),
		PaidAmount: decimal.Zero, RequiredConfirmations: 2, Status: domain.OrderStatusPending, Version: 1,
		ExpiresAt: now.Add(30 * time.Minute), GraceUntil: now.Add(60 * time.Minute), CreatedAt: now, UpdatedAt: now,
	}
	if err := st.CreateOrder(ctx, ord); err != nil {
		t.Fatalf("create order: %v", err)
	}

	svc := settlement.NewService(st, nil)
	ev := domain.TransferEvent{
		Chain: "base", Asset: "USDC", TxHash: "0xgrace_tx", LogIndex: 0,
		BlockNumber: 2000, BlockHash: "0xblk2000", FromAddress: "0x4444444444444444444444444444444444444444",
		ToAddress: walletAddr, AmountRaw: "10000100", Decimals: 6,
	}
	if err := svc.HandleTransferEvents(ctx, "base", 2000, []domain.TransferEvent{ev}); err != nil {
		t.Fatalf("handle transfer: %v", err)
	}

	// 1. Transient domain.ErrNotFound at latestBlock = 2001 (within 3-block grace) MUST NOT mark is_reorged=1.
	flaky := &flakyReceiptScanner{chainID: "base", err: domain.ErrNotFound}
	if err := svc.AdvanceConfirmations(ctx, "base", 2001, flaky); err != nil {
		t.Fatalf("advance during transient null receipt: %v", err)
	}
	got, _ := st.GetOrderByID(ctx, "default", ord.ID)
	if got.Status == domain.OrderStatusPending {
		t.Fatalf("transient null receipt within grace window erroneously rolled back order to pending")
	}

	// 2. When RPC catches up on next tick, tx confirms and settles order to paid!
	flaky.err = nil
	flaky.blkNum = 2000
	flaky.blkHash = "0xblk2000"
	if err := svc.AdvanceConfirmations(ctx, "base", 2002, flaky); err != nil {
		t.Fatalf("advance after rpc catchup: %v", err)
	}
	got, _ = st.GetOrderByID(ctx, "default", ord.ID)
	if got.Status != domain.OrderStatusPaid {
		t.Fatalf("expected order to settle as paid after transient null receipt healed, got %s", got.Status)
	}

	// 3. Separate order where receipt remains missing PAST 3-block grace window MUST roll back as reorged.
	ordReorg := &domain.Order{
		ID: "ord_reorg_grace", TenantID: "default", ProjectID: proj.ID, MerchantOrderID: "G-2", CheckoutToken: "chk_grace2",
		FiatCurrency: "USD", FiatAmount: decimal.RequireFromString("20.00"), LockedRate: decimal.NewFromInt(1),
		Chain: "base", Asset: "USDC", ReceiveAddress: walletAddr, ExpectedAmount: decimal.RequireFromString("20.0002"),
		PaidAmount: decimal.Zero, RequiredConfirmations: 5, Status: domain.OrderStatusPending, Version: 1,
		ExpiresAt: now.Add(30 * time.Minute), GraceUntil: now.Add(60 * time.Minute), CreatedAt: now, UpdatedAt: now,
	}
	if err := st.CreateOrder(ctx, ordReorg); err != nil {
		t.Fatalf("create ordReorg: %v", err)
	}
	ev2 := domain.TransferEvent{
		Chain: "base", Asset: "USDC", TxHash: "0xreorged_tx", LogIndex: 0,
		BlockNumber: 3000, BlockHash: "0xblk3000", FromAddress: "0x4444444444444444444444444444444444444444",
		ToAddress: walletAddr, AmountRaw: "20000200", Decimals: 6,
	}
	if err := svc.HandleTransferEvents(ctx, "base", 3000, []domain.TransferEvent{ev2}); err != nil {
		t.Fatalf("handle ev2: %v", err)
	}
	flaky.err = domain.ErrNotFound
	if err := svc.AdvanceConfirmations(ctx, "base", 3004, flaky); err != nil {
		t.Fatalf("advance past grace window: %v", err)
	}
	gotReorg, _ := st.GetOrderByID(ctx, "default", ordReorg.ID)
	if gotReorg.Status != domain.OrderStatusPending {
		t.Fatalf("expected missing receipt past grace window to roll back order to pending, got %s", gotReorg.Status)
	}
}

func TestSettlement_ShallowReorgReincludedInNewBlock(t *testing.T) {
	ctx := context.Background()
	st, err := sqlite.Open(ctx, filepath.Join(t.TempDir(), "shallow_reorg.db"))
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	defer func() { _ = st.Close() }()
	if err := st.Migrate(ctx); err != nil {
		t.Fatalf("migrate: %v", err)
	}

	now := time.Now().UTC()
	proj := &domain.Project{
		ID: "proj_sr", TenantID: "default", Name: "Shallow Reorg Shop",
		APIKey: "pk_sr", APISecretEnc: "enc", OrderTTLSeconds: 1800, GracePeriodSeconds: 1800, CreatedAt: now,
	}
	if err := st.CreateProject(ctx, proj); err != nil {
		t.Fatalf("create project: %v", err)
	}
	walletAddr := "0x5555555555555555555555555555555555555555"
	ord := &domain.Order{
		ID: "ord_sr", TenantID: "default", ProjectID: proj.ID, MerchantOrderID: "SR-1", CheckoutToken: "chk_sr",
		FiatCurrency: "USD", FiatAmount: decimal.RequireFromString("10.00"), LockedRate: decimal.NewFromInt(1),
		Chain: "base", Asset: "USDC", ReceiveAddress: walletAddr, ExpectedAmount: decimal.RequireFromString("10.0001"),
		PaidAmount: decimal.Zero, RequiredConfirmations: 3, Status: domain.OrderStatusPending, Version: 1,
		ExpiresAt: now.Add(30 * time.Minute), GraceUntil: now.Add(60 * time.Minute), CreatedAt: now, UpdatedAt: now,
	}
	if err := st.CreateOrder(ctx, ord); err != nil {
		t.Fatalf("create order: %v", err)
	}

	sc := mock.NewScanner("base", 1001)
	sc.EmitTransfer(domain.TransferEvent{
		Chain: "base", Asset: "USDC", TxHash: "0xtx_shallow", LogIndex: 0,
		BlockNumber: 1001, BlockHash: "0xblk1001_old",
		FromAddress: "0x6666666666666666666666666666666666666666", ToAddress: walletAddr,
		AmountRaw: "10000100", Decimals: 6,
	})
	svc := settlement.NewService(st, nil)
	evs, _ := sc.ScanBlockRange(ctx, 1001, 1001, []string{walletAddr})
	if err := svc.HandleTransferEvents(ctx, "base", 1001, evs); err != nil {
		t.Fatalf("handle transfer: %v", err)
	}

	// Shallow reorg: tx is not reverted, just re-included in canonical block 1002 with a new blockHash.
	sc.SimulateShallowReorg("0xtx_shallow", 1002, "0xblk1002_new")
	if err := svc.AdvanceConfirmations(ctx, "base", 1002, sc); err != nil {
		t.Fatalf("advance after shallow reorg: %v", err)
	}
	got, _ := st.GetOrderByID(ctx, "default", ord.ID)
	if got.Status == domain.OrderStatusPending {
		t.Fatalf("shallow reorg re-included in new block MUST NOT roll back order to pending")
	}
	txs, _ := st.ListTransactionsByOrder(ctx, ord.ID)
	if len(txs) != 1 || txs[0].IsReorged || txs[0].BlockNumber != 1002 || txs[0].BlockHash != "0xblk1002_new" {
		t.Fatalf("expected tx updated in place to block 1002/0xblk1002_new without is_reorged, got %+v", txs)
	}

	// Advance confirmations to >= 3 -> order MUST settle to paid.
	if err := svc.AdvanceConfirmations(ctx, "base", 1005, sc); err != nil {
		t.Fatalf("advance to finalized: %v", err)
	}
	got, _ = st.GetOrderByID(ctx, "default", ord.ID)
	if got.Status != domain.OrderStatusPaid {
		t.Fatalf("expected order to settle to paid after shallow reorg recovery, got %s", got.Status)
	}
}
