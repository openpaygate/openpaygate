package sqlite

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/openpaygate/openpaygate/pkg/domain"
)

func TestChainAndTokenConfigsCRUD(t *testing.T) {
	ctx := context.Background()
	st, err := Open(ctx, filepath.Join(t.TempDir(), "chains.db"))
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	defer st.Close()
	if err := st.Migrate(ctx); err != nil {
		t.Fatalf("migrate: %v", err)
	}

	cc := &domain.ChainConfig{
		ChainID:               "bsc",
		Name:                  "BNB Smart Chain",
		Family:                "evm",
		TokenStandard:         "BEP-20",
		EVMChainID:            56,
		ExplorerTxBaseURL:     "https://bscscan.com/tx/",
		ExplorerTokenBaseURL:  "https://bscscan.com/token/",
		RPCURLs:               []string{"https://bsc-dataseed.binance.org"},
		RequiredConfirmations: 15,
		ReorgLookbackBlocks:   20,
		MaxScanBlockRange:     200,
		IsEnabled:             true,
		SortOrder:             10,
	}
	if err := st.UpsertChainConfig(ctx, cc); err != nil {
		t.Fatalf("upsert chain config: %v", err)
	}

	got, err := st.GetChainConfig(ctx, "bsc")
	if err != nil {
		t.Fatalf("get chain config: %v", err)
	}
	if !got.IsEnabled || len(got.RPCURLs) != 1 || got.EVMChainID != 56 {
		t.Fatalf("unexpected chain config: %+v", got)
	}

	tok := &domain.TokenConfig{
		ID:              "tok_test_fdusd",
		ChainID:         "bsc",
		Symbol:          "FDUSD",
		Aliases:         []string{"FDUSD0"},
		ContractAddress: "0xc5f0f7b66764f6ec8c8dff7ba683102295e16409",
		Decimals:        18,
		IsEnabled:       true,
		SortOrder:       20,
	}
	if err := st.CreateTokenConfig(ctx, tok); err != nil {
		t.Fatalf("create token config: %v", err)
	}

	list, err := st.ListTokenConfigs(ctx, "bsc")
	if err != nil || len(list) != 1 || list[0].Symbol != "FDUSD" || len(list[0].Aliases) != 1 {
		t.Fatalf("unexpected token list: %+v err=%v", list, err)
	}

	tok.IsEnabled = false
	if err := st.UpdateTokenConfig(ctx, tok); err != nil {
		t.Fatalf("update token config: %v", err)
	}
	updated, err := st.GetTokenConfigByID(ctx, tok.ID)
	if err != nil || updated.IsEnabled {
		t.Fatalf("expected disabled token, got %+v err=%v", updated, err)
	}

	if err := st.DeleteTokenConfig(ctx, tok.ID); err != nil {
		t.Fatalf("delete token config: %v", err)
	}
	list, err = st.ListTokenConfigs(ctx, "bsc")
	if err != nil || len(list) != 0 {
		t.Fatalf("expected empty token list after delete, got %+v err=%v", list, err)
	}

	if err := st.SetSystemSettings(ctx, map[string]string{
		"rate_markup_bps":  "150",
		"telegram_enabled": "true",
	}); err != nil {
		t.Fatalf("set system settings: %v", err)
	}
	settings, err := st.GetSystemSettings(ctx)
	if err != nil {
		t.Fatalf("get system settings: %v", err)
	}
	if settings["rate_markup_bps"] != "150" || settings["telegram_enabled"] != "true" {
		t.Fatalf("unexpected system settings: %+v", settings)
	}
}
