package main

import (
	"bytes"
	"context"
	"path/filepath"
	"slices"
	"testing"

	"github.com/openpaygate/openpaygate/internal/api/admin"
	"github.com/openpaygate/openpaygate/internal/config"
	"github.com/openpaygate/openpaygate/pkg/scanner"
	"github.com/openpaygate/openpaygate/pkg/store/sqlite"
)

func TestSeedChainConfigsIfEmpty_FreeRPCDefaults(t *testing.T) {
	ctx := context.Background()
	st, err := sqlite.Open(ctx, filepath.Join(t.TempDir(), "seed_defaults.db"))
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	defer func() { _ = st.Close() }()
	if err := st.Migrate(ctx); err != nil {
		t.Fatalf("migrate: %v", err)
	}

	cfg := &config.Config{
		MasterKey:      bytes.Repeat([]byte{0x11}, 32),
		PolygonRPCURLs: []string{"https://poly.example"},
		BaseRPCURLs:    []string{"https://base.example"},
	}
	if err := scanner.SeedChainConfigs(ctx, st, seedOptionsFromConfig(cfg)); err != nil {
		t.Fatalf("SeedChainConfigs: %v", err)
	}

	poly, err := st.GetChainConfig(ctx, "polygon")
	if err != nil {
		t.Fatalf("get polygon: %v", err)
	}
	if poly.RequiredConfirmations != 20 || poly.ReorgLookbackBlocks != 64 || poly.MaxScanBlockRange != 80 || !poly.IsEnabled {
		t.Fatalf("unexpected polygon defaults: %+v", poly)
	}

	base, err := st.GetChainConfig(ctx, "base")
	if err != nil {
		t.Fatalf("get base: %v", err)
	}
	if base.RequiredConfirmations != 20 || base.ReorgLookbackBlocks != 30 || base.MaxScanBlockRange != 80 || !base.IsEnabled {
		t.Fatalf("unexpected base defaults: %+v", base)
	}
}

func TestSeedSystemSettingsIfEmpty_IdempotentBackfill(t *testing.T) {
	ctx := context.Background()
	st, err := sqlite.Open(ctx, filepath.Join(t.TempDir(), "seed_settings.db"))
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	defer func() { _ = st.Close() }()
	if err := st.Migrate(ctx); err != nil {
		t.Fatalf("migrate: %v", err)
	}

	// Simulate an upgraded database that already has admin-customized FX & Telegram settings
	// but predates scanner_interval_seconds / scanner_idle_interval_seconds.
	if err := st.SetSystemSettings(ctx, map[string]string{
		admin.SettingRateMarkupBps:   "150",
		admin.SettingTelegramEnabled: "true",
		admin.SettingTelegramChatID:  "-100999",
	}); err != nil {
		t.Fatalf("preseed settings: %v", err)
	}

	cfg := &config.Config{
		MasterKey:                  bytes.Repeat([]byte{0x22}, 32),
		RateMarkupBps:              0,
		TelegramChatID:             "",
		ScannerIntervalSeconds:     6,
		ScannerIdleIntervalSeconds: 20,
	}
	if err := seedSystemSettingsIfEmpty(ctx, st, cfg); err != nil {
		t.Fatalf("seedSystemSettingsIfEmpty: %v", err)
	}

	got, err := st.GetSystemSettings(ctx)
	if err != nil {
		t.Fatalf("GetSystemSettings: %v", err)
	}
	if got[admin.SettingRateMarkupBps] != "150" {
		t.Fatalf("rate_markup_bps overwritten: got %q, want 150", got[admin.SettingRateMarkupBps])
	}
	if got[admin.SettingTelegramEnabled] != "true" || got[admin.SettingTelegramChatID] != "-100999" {
		t.Fatalf("telegram settings overwritten: %+v", got)
	}
	if got[admin.SettingScannerIntervalSeconds] != "6" || got[admin.SettingScannerIdleIntervalSeconds] != "20" {
		t.Fatalf("missing scanner intervals not backfilled: %+v", got)
	}

	// Re-running with different config values must never overwrite existing DB keys.
	cfg2 := &config.Config{
		MasterKey:                  bytes.Repeat([]byte{0x22}, 32),
		ScannerIntervalSeconds:     2,
		ScannerIdleIntervalSeconds: 10,
	}
	if err := seedSystemSettingsIfEmpty(ctx, st, cfg2); err != nil {
		t.Fatalf("second seedSystemSettingsIfEmpty: %v", err)
	}
	got2, err := st.GetSystemSettings(ctx)
	if err != nil {
		t.Fatalf("GetSystemSettings second: %v", err)
	}
	if got2[admin.SettingScannerIntervalSeconds] != "6" || got2[admin.SettingScannerIdleIntervalSeconds] != "20" {
		t.Fatalf("existing scanner intervals overwritten on second run: %+v", got2)
	}
}

func TestSeedChainConfigsIfEmpty_BackfillEmptyAndPreserveConfigured(t *testing.T) {
	ctx := context.Background()
	st, err := sqlite.Open(ctx, filepath.Join(t.TempDir(), "seed_chains_upgrade.db"))
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	defer func() { _ = st.Close() }()
	if err := st.Migrate(ctx); err != nil {
		t.Fatalf("migrate: %v", err)
	}

	masterKey := bytes.Repeat([]byte{0x33}, 32)
	// First boot: polygon has no RPCs (disabled), base has a DB-configured RPC (enabled).
	if err := scanner.SeedChainConfigs(ctx, st, seedOptionsFromConfig(&config.Config{
		MasterKey:   masterKey,
		BaseRPCURLs: []string{"https://db-base.example"},
	})); err != nil {
		t.Fatalf("first SeedChainConfigs: %v", err)
	}

	polyBefore, err := st.GetChainConfig(ctx, "polygon")
	if err != nil || polyBefore.IsEnabled || len(polyBefore.RPCURLs) != 0 {
		t.Fatalf("expected polygon disabled with empty RPCs initially, got %+v err=%v", polyBefore, err)
	}
	tokensBefore, err := st.ListTokenConfigs(ctx, "polygon")
	if err != nil || len(tokensBefore) == 0 {
		t.Fatalf("expected default polygon tokens seeded, got %d err=%v", len(tokensBefore), err)
	}

	// Second boot: .env now supplies PolygonRPCURLs AND a different BaseRPCURLs.
	if err := scanner.SeedChainConfigs(ctx, st, seedOptionsFromConfig(&config.Config{
		MasterKey:      masterKey,
		PolygonRPCURLs: []string{"https://env-poly-1.example", "https://env-poly-2.example"},
		BaseRPCURLs:    []string{"https://env-base-override.example"},
	})); err != nil {
		t.Fatalf("second SeedChainConfigs: %v", err)
	}

	polyAfter, err := st.GetChainConfig(ctx, "polygon")
	if err != nil {
		t.Fatalf("get polygon after: %v", err)
	}
	if !polyAfter.IsEnabled || !slices.Equal(polyAfter.RPCURLs, []string{"https://env-poly-1.example", "https://env-poly-2.example"}) {
		t.Fatalf("expected empty disabled polygon to be backfilled and enabled, got %+v", polyAfter)
	}
	tokensAfter, err := st.ListTokenConfigs(ctx, "polygon")
	if err != nil || len(tokensAfter) != len(tokensBefore) {
		t.Fatalf("expected polygon tokens preserved (%d -> %d), err=%v", len(tokensBefore), len(tokensAfter), err)
	}

	baseAfter, err := st.GetChainConfig(ctx, "base")
	if err != nil {
		t.Fatalf("get base after: %v", err)
	}
	if !slices.Equal(baseAfter.RPCURLs, []string{"https://db-base.example"}) {
		t.Fatalf("expected existing DB base RPCs preserved, got %+v", baseAfter.RPCURLs)
	}
}
