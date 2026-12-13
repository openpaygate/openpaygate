package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"golang.org/x/crypto/bcrypt"

	"github.com/openpaygate/openpaygate/internal/api"
	"github.com/openpaygate/openpaygate/internal/api/admin"
	"github.com/openpaygate/openpaygate/internal/api/demo"
	"github.com/openpaygate/openpaygate/internal/api/easypay"
	v1 "github.com/openpaygate/openpaygate/internal/api/v1"
	"github.com/openpaygate/openpaygate/internal/chain"
	"github.com/openpaygate/openpaygate/internal/config"
	"github.com/openpaygate/openpaygate/internal/domain"
	"github.com/openpaygate/openpaygate/internal/events"
	"github.com/openpaygate/openpaygate/internal/notify"
	"github.com/openpaygate/openpaygate/internal/order"
	"github.com/openpaygate/openpaygate/internal/rate"
	"github.com/openpaygate/openpaygate/internal/saas"
	"github.com/openpaygate/openpaygate/internal/scanner"
	"github.com/openpaygate/openpaygate/internal/scanner/evm"
	"github.com/openpaygate/openpaygate/internal/scanner/solana"
	"github.com/openpaygate/openpaygate/internal/scanner/tron"
	"github.com/openpaygate/openpaygate/internal/security"
	"github.com/openpaygate/openpaygate/internal/settlement"
	"github.com/openpaygate/openpaygate/internal/store/sqlite"
	"github.com/openpaygate/openpaygate/internal/webhook"
	"github.com/openpaygate/openpaygate/web"
)

func main() {
	cmd := "serve"
	if len(os.Args) > 1 {
		cmd = os.Args[1]
	}

	switch cmd {
	case "gen-key":
		key, err := security.RandomHex(32)
		if err != nil {
			fmt.Fprintf(os.Stderr, "gen-key failed: %v\n", err)
			os.Exit(1)
		}
		fmt.Println(key)
	case "reset-password":
		if err := runResetPassword(os.Args[2:]); err != nil {
			fmt.Fprintf(os.Stderr, "reset-password failed: %v\n", err)
			os.Exit(1)
		}
	case "healthcheck":
		if err := runHealthcheck(); err != nil {
			fmt.Fprintf(os.Stderr, "healthcheck failed: %v\n", err)
			os.Exit(1)
		}
	case "migrate":
		if err := runMigrate(); err != nil {
			fmt.Fprintf(os.Stderr, "migrate failed: %v\n", err)
			os.Exit(1)
		}
	case "serve":
		if err := runServe(); err != nil {
			fmt.Fprintf(os.Stderr, "server exited with error: %v\n", err)
			os.Exit(1)
		}
	default:
		fmt.Fprintf(os.Stderr, "unknown command %q (supported: serve, migrate, healthcheck, gen-key, reset-password)\n", cmd)
		os.Exit(2)
	}
}

func runResetPassword(args []string) error {
	fs := flag.NewFlagSet("reset-password", flag.ContinueOnError)
	username := fs.String("username", "admin", "Admin username to reset")
	password := fs.String("password", "", "New strong password (>=10 chars)")
	disableTOTP := fs.Bool("disable-totp", false, "Also disable TOTP 2FA for this admin user")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if len(*password) < 10 {
		return fmt.Errorf("--password must be at least 10 characters")
	}

	cfg, err := config.Load()
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	st, err := sqlite.Open(ctx, cfg.DBDSN)
	if err != nil {
		return err
	}
	defer func() { _ = st.Close() }()

	u, err := st.GetAdminUserByUsername(ctx, strings.TrimSpace(*username))
	if err != nil {
		return fmt.Errorf("admin user %q not found: %w", *username, err)
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(*password), bcrypt.DefaultCost)
	if err != nil {
		return err
	}
	u.PasswordHash = string(hash)
	u.MustChangePassword = false
	if *disableTOTP {
		u.TOTPEnabled = false
		u.TOTPSecretEnc = ""
	}
	u.UpdatedAt = time.Now().UTC()
	if err := st.UpdateAdminUser(ctx, u); err != nil {
		return err
	}
	_ = st.DeleteAdminSessionsByUser(ctx, u.ID)
	fmt.Printf("Password reset successfully for admin user %q (all existing sessions revoked).\n", u.Username)
	return nil
}

func runHealthcheck() error {
	addr := os.Getenv("HTTP_ADDR")
	if addr == "" {
		addr = ":8080"
	}
	if addr[0] == ':' {
		addr = "127.0.0.1" + addr
	}
	client := &http.Client{Timeout: 3 * time.Second}
	resp, err := client.Get("http://" + addr + "/healthz")
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("unexpected status %d", resp.StatusCode)
	}
	return nil
}

func runMigrate() error {
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	st, err := sqlite.Open(ctx, cfg.DBDSN)
	if err != nil {
		return err
	}
	defer func() { _ = st.Close() }()
	return st.Migrate(ctx)
}

func parseLogLevel(lvl string) slog.Level {
	switch strings.ToLower(strings.TrimSpace(lvl)) {
	case "debug":
		return slog.LevelDebug
	case "warn", "warning":
		return slog.LevelWarn
	case "error":
		return slog.LevelError
	default:
		return slog.LevelInfo
	}
}

func runServe() error {
	cfg, err := config.Load()
	if err != nil {
		return err
	}

	logger := slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: parseLogLevel(cfg.LogLevel)}))
	slog.SetDefault(logger)

	if cfg.UsingExampleKey {
		if isPublicHTTPSURL(cfg.AppBaseURL) && !strings.EqualFold(os.Getenv("ALLOW_EXAMPLE_MASTER_KEY"), "true") {
			return fmt.Errorf("refusing to start on public HTTPS URL (%s) with the default example APP_MASTER_KEY; generate a unique 32-byte key with `openpaygate gen-key` or `openssl rand -hex 32`", cfg.AppBaseURL)
		}
		logger.Warn("APP_MASTER_KEY is using the default example value; generate a unique key with `openssl rand -hex 32` before production use")
	}
	if cfg.SessionCookieSecure && strings.HasPrefix(strings.ToLower(cfg.AppBaseURL), "http://") {
		logger.Warn("SESSION_COOKIE_SECURE=true with http:// APP_BASE_URL may prevent admin login over plain HTTP; use HTTPS in production or set SESSION_COOKIE_SECURE=false for local HTTP testing", "app_base_url", cfg.AppBaseURL)
	}
	if cfg.DBDriver != "sqlite" {
		return fmt.Errorf("DB_DRIVER=%s is planned for v0.2; v0.1 supports sqlite", cfg.DBDriver)
	}

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	st, err := sqlite.Open(ctx, cfg.DBDSN)
	if err != nil {
		return err
	}
	defer func() { _ = st.Close() }()

	if err := st.Migrate(ctx); err != nil {
		return fmt.Errorf("auto-migrate: %w", err)
	}
	if err := seedChainConfigsIfEmpty(ctx, st, cfg); err != nil {
		return fmt.Errorf("seed chain configs: %w", err)
	}
	if err := seedSystemSettingsIfEmpty(ctx, st, cfg); err != nil {
		return fmt.Errorf("seed system settings: %w", err)
	}
	if cfg.DemoMode {
		if err := demo.SeedDemoData(ctx, st, cfg.MasterKey, cfg.AppBaseURL); err != nil {
			return fmt.Errorf("seed demo data: %w", err)
		}
		logger.Info("DEMO_MODE enabled: seeded demo admin, project, and Anvil watch-only wallets", "faucet_url", cfg.DemoFaucetURL, "reset_hours", cfg.DemoResetHours)
	}
	if err := admin.SyncChainRegistry(ctx, st); err != nil {
		return fmt.Errorf("sync chain registry: %w", err)
	}
	rtSettings, err := admin.LoadRuntimeSettings(ctx, st, cfg.MasterKey)
	if err != nil {
		return fmt.Errorf("load runtime settings: %w", err)
	}

	// Wire core services (Single Codebase, Dual Mode DI)
	rateProv := rate.NewProviderWithOptions(rtSettings.RateMarkupBps, rtSettings.RateFixedOverrides)
	locker := order.NewMemoryLocker()
	quotaGuard := saas.NewNoopQuotaGuard()
	orderHub := events.NewOrderHub()
	orderSvc := order.NewService(st, rateProv, locker, quotaGuard, cfg.WebhookAllowHTTP)
	orderSvc.SetOrderHub(orderHub)
	whDispatcher := webhook.NewDispatcher(st, cfg.MasterKey, cfg.WebhookAllowHTTP)
	settleSvc := settlement.NewService(st, whDispatcher.Nudge)
	settleSvc.SetOrderHub(orderHub)
	tgNotifier := notify.NewDynamicTelegramNotifier(rtSettings.TelegramEnabled, rtSettings.TelegramBotToken, rtSettings.TelegramChatID)
	settleSvc.SetAlertHandler(tgNotifier.SendAsync)

	// Build enabled chain scanners from DB-backed chain_configs
	dbChains, err := st.ListChainConfigs(ctx)
	if err != nil {
		return fmt.Errorf("load chain configs: %w", err)
	}
	var scanners []domain.ChainScanner
	for _, cc := range dbChains {
		sc, err := buildChainScanner(cc, cfg.MasterKey)
		if err != nil {
			logger.Warn("failed to initialize scanner", "chain", cc.ChainID, "err", err)
			continue
		}
		if sc != nil {
			scanners = append(scanners, sc)
		}
	}
	scanInterval := time.Duration(rtSettings.ScannerIntervalSeconds) * time.Second
	scanIdleInterval := time.Duration(rtSettings.ScannerIdleIntervalSeconds) * time.Second
	if cfg.DemoMode {
		if rawSettings, rErr := st.GetSystemSettings(ctx); rErr == nil && strings.TrimSpace(rawSettings[admin.SettingScannerIdleIntervalSeconds]) == "" {
			scanIdleInterval = scanInterval
		}
	}
	scanMgr := scanner.NewManager(st, settleSvc, scanners, scanInterval)
	scanMgr.SetIntervals(scanInterval, scanIdleInterval)
	orderSvc.SetActiveChainChecker(scanMgr.HasChain)
	orderSvc.SetOrderActivatedHandler(scanMgr.NudgeChain)

	// HTTP Router + Embedded Vite SPA
	v1Handler := v1.NewHandler(st, orderSvc, cfg.MasterKey, cfg.AppBaseURL)
	v1Handler.SetActiveChainChecker(scanMgr.HasChain)
	v1Handler.SetOrderHub(orderHub)
	adminHandler := admin.NewHandler(st, orderSvc, settleSvc, cfg.MasterKey, cfg.AppBaseURL, cfg.SessionCookieSecure, cfg.WebhookAllowHTTP)
	adminHandler.SetWebhookNudge(whDispatcher.Nudge)
	adminHandler.SetHealthProvider(func() any { return scanMgr.HealthSnapshots() })
	adminHandler.SetActiveChainChecker(scanMgr.HasChain)
	adminHandler.SetUsingExampleKey(cfg.UsingExampleKey)
	adminHandler.SetRateProvider(rateProv)
	adminHandler.SetSettingsReloadHandler(func() {
		reloadCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		rs, err := admin.LoadRuntimeSettings(reloadCtx, st, cfg.MasterKey)
		if err != nil {
			logger.Warn("hot-reload system settings failed", "err", err)
			return
		}
		rateProv.UpdateOptions(rs.RateMarkupBps, rs.RateFixedOverrides)
		tgNotifier.Update(rs.TelegramEnabled, rs.TelegramBotToken, rs.TelegramChatID)
		scanMgr.SetIntervals(
			time.Duration(rs.ScannerIntervalSeconds)*time.Second,
			time.Duration(rs.ScannerIdleIntervalSeconds)*time.Second,
		)
		logger.Info("system settings hot-reloaded",
			"rate_markup_bps", rs.RateMarkupBps,
			"telegram_enabled", rs.TelegramEnabled,
			"scanner_interval_seconds", rs.ScannerIntervalSeconds,
			"scanner_idle_interval_seconds", rs.ScannerIdleIntervalSeconds,
		)
	})
	adminHandler.SetChainReloadHandler(func(chainID string) {
		reloadCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		cc, err := st.GetChainConfig(reloadCtx, chainID)
		if err != nil {
			scanMgr.ReloadChain(chainID, nil)
			return
		}
		sc, err := buildChainScanner(cc, cfg.MasterKey)
		if err != nil {
			logger.Warn("hot-reload scanner failed", "chain", chainID, "err", err)
			scanMgr.ReloadChain(chainID, nil)
			return
		}
		scanMgr.ReloadChain(chainID, sc)
	})
	var demoHandler *demo.Handler
	if cfg.DemoMode {
		demoHandler = demo.NewHandler(demo.Options{
			Store:                   st,
			Orders:                  orderSvc,
			MasterKey:               cfg.MasterKey,
			AppBaseURL:              cfg.AppBaseURL,
			DBDriver:                cfg.DBDriver,
			FaucetURL:               cfg.DemoFaucetURL,
			ResetHours:              cfg.DemoResetHours,
			RateLimitRPM:            cfg.DemoRateLimitRPM,
			CookieSecure:            cfg.SessionCookieSecure,
			WebhookReceiverEnabled:  cfg.DemoWebhookReceiverEnabled,
			DemoActionRateLimitFunc: api.RateLimitByIP(cfg.DemoRateLimitRPM),
		})
		if cfg.DemoWebhookReceiverEnabled {
			whDispatcher.SetDemoInternalReceiver(demoHandler.MockWebhookURL(), demoHandler.HandleInternalWebhook)
		}
	}

	router := api.NewRouter(api.RouterDeps{
		Store:            st,
		V1Handler:        v1Handler,
		EasyPay:          easypay.NewHandler(st, orderSvc, cfg.MasterKey, cfg.AppBaseURL),
		Admin:            adminHandler,
		Demo:             demoHandler,
		DemoMode:         cfg.DemoMode,
		DemoRateLimitRPM: cfg.DemoRateLimitRPM,
		FrontendFS:       web.DistFS(),
		TrustedProxy:     cfg.TrustedProxy,
		MetricsToken:     cfg.MetricsToken,
	})

	srv := &http.Server{
		Addr:              cfg.HTTPAddr,
		Handler:           router,
		ReadHeaderTimeout: 10 * time.Second,
	}

	// Start background workers with ordered graceful shutdown
	workerCtx, cancelWorkers := context.WithCancel(context.Background())
	var wg sync.WaitGroup

	wg.Add(1)
	go func() {
		defer wg.Done()
		whDispatcher.Run(workerCtx)
	}()

	wg.Add(1)
	go func() {
		defer wg.Done()
		scanMgr.Run(workerCtx)
	}()

	wg.Add(1)
	go func() {
		defer wg.Done()
		expireTicker := time.NewTicker(15 * time.Second)
		defer expireTicker.Stop()
		sessionCleanupTicker := time.NewTicker(1 * time.Hour)
		defer sessionCleanupTicker.Stop()
		for {
			select {
			case <-workerCtx.Done():
				return
			case <-expireTicker.C:
				if err := settleSvc.ExpireOrders(workerCtx); err != nil {
					logger.Warn("expire orders failed", "err", err)
				}
			case <-sessionCleanupTicker.C:
				if removed, err := st.DeleteExpiredAdminSessions(workerCtx, time.Now().UTC()); err != nil {
					logger.Warn("cleanup expired admin sessions failed", "err", err)
				} else if removed > 0 {
					logger.Info("cleaned up expired admin sessions", "count", removed)
				}
			}
		}
	}()

	errCh := make(chan error, 1)
	go func() {
		logger.Info("starting OpenPayGate server", "addr", cfg.HTTPAddr, "mode", cfg.DeploymentMode, "scanners", len(scanners))
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			errCh <- err
		}
		close(errCh)
	}()

	select {
	case <-ctx.Done():
		logger.Info("shutdown signal received, draining HTTP then workers")
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		_ = srv.Shutdown(shutdownCtx)
		cancelWorkers()
		wg.Wait()
		return nil
	case err := <-errCh:
		cancelWorkers()
		wg.Wait()
		return err
	}
}

func seedChainConfigsIfEmpty(ctx context.Context, st domain.Store, cfg *config.Config) error {
	existing, err := st.ListChainConfigs(ctx)
	if err != nil {
		return err
	}
	existingByID := make(map[string]*domain.ChainConfig, len(existing))
	for _, c := range existing {
		existingByID[c.ChainID] = c
	}

	envRPC := map[string][]string{
		"tron":     cfg.TronRPCURLs,
		"solana":   cfg.SolanaRPCURLs,
		"bsc":      cfg.BSCRPCURLs,
		"base":     cfg.BaseRPCURLs,
		"ethereum": cfg.ETHRPCURLs,
		"polygon":  cfg.PolygonRPCURLs,
		"arbitrum": cfg.ArbitrumRPCURLs,
	}
	now := time.Now().UTC()
	for idx, cm := range chain.DefaultChains() {
		urls := envRPC[cm.ID]
		if cur, exists := existingByID[cm.ID]; exists {
			if !cur.IsEnabled && len(cur.RPCURLs) == 0 && len(urls) > 0 {
				cur.RPCURLs = urls
				cur.IsEnabled = true
				cur.UpdatedAt = now
				if cm.ID == "tron" && cfg.TronAPIKey != "" && cur.APIKeyEnc == "" {
					enc, err := security.EncryptAESGCM(cfg.MasterKey, []byte(cfg.TronAPIKey))
					if err != nil {
						return err
					}
					cur.APIKeyEnc = enc
				}
				if err := st.UpsertChainConfig(ctx, cur); err != nil {
					return err
				}
				slog.Info("backfilled empty chain RPC configuration from environment", "chain", cm.ID, "rpc_count", len(urls))
			} else if len(cur.RPCURLs) > 0 && len(urls) > 0 {
				slog.Info("chain RPC already configured in database; keeping admin database configuration", "chain", cm.ID)
			}
			continue
		}
		apiKeyEnc := ""
		if cm.ID == "tron" && cfg.TronAPIKey != "" {
			enc, err := security.EncryptAESGCM(cfg.MasterKey, []byte(cfg.TronAPIKey))
			if err != nil {
				return err
			}
			apiKeyEnc = enc
		}
		cc := &domain.ChainConfig{
			ChainID:               cm.ID,
			Name:                  cm.Name,
			Family:                string(cm.Family),
			TokenStandard:         cm.TokenStandard,
			EVMChainID:            cm.EVMChainID,
			ExplorerTxBaseURL:     cm.ExplorerTxBaseURL,
			ExplorerTokenBaseURL:  cm.ExplorerTokenBaseURL,
			RPCURLs:               urls,
			APIKeyEnc:             apiKeyEnc,
			RequiredConfirmations: cm.RequiredConfirmations,
			ReorgLookbackBlocks:   cm.ReorgLookbackBlocks,
			MaxScanBlockRange:     cm.MaxScanBlockRange,
			IsEnabled:             len(urls) > 0,
			SortOrder:             idx * 10,
			UpdatedAt:             now,
		}
		if err := st.UpsertChainConfig(ctx, cc); err != nil {
			return err
		}

		tIdx := 0
		for _, tm := range cm.Tokens {
			tid, err := security.RandomHex(8)
			if err != nil {
				return fmt.Errorf("generate token id: %w", err)
			}
			tc := &domain.TokenConfig{
				ID:              "tok_" + tid,
				ChainID:         cm.ID,
				Symbol:          tm.Symbol,
				Aliases:         tm.Aliases,
				ContractAddress: tm.ContractAddress,
				Decimals:        tm.Decimals,
				IsEnabled:       true,
				SortOrder:       tIdx * 10,
				CreatedAt:       now,
				UpdatedAt:       now,
			}
			if err := st.CreateTokenConfig(ctx, tc); err != nil {
				return err
			}
			tIdx++
		}
	}
	return nil
}

func seedSystemSettingsIfEmpty(ctx context.Context, st domain.Store, cfg *config.Config) error {
	existing, err := st.GetSystemSettings(ctx)
	if err != nil {
		return err
	}
	overrides := make(map[string]string, len(cfg.RateFixedOverrides))
	for k, v := range cfg.RateFixedOverrides {
		overrides[k] = v.String()
	}
	overridesJSON, _ := json.Marshal(overrides)

	tgEnc := ""
	if cfg.TelegramBotToken != "" {
		enc, err := security.EncryptAESGCM(cfg.MasterKey, []byte(cfg.TelegramBotToken))
		if err != nil {
			return err
		}
		tgEnc = enc
	}
	tgEnabled := "false"
	if cfg.TelegramBotToken != "" && cfg.TelegramChatID != "" {
		tgEnabled = "true"
	}

	scanInterval := cfg.ScannerIntervalSeconds
	if scanInterval <= 0 {
		scanInterval = 4
	}
	scanIdleInterval := cfg.ScannerIdleIntervalSeconds
	if scanIdleInterval <= 0 {
		if cfg.DemoMode {
			scanIdleInterval = scanInterval
		} else {
			scanIdleInterval = 15
		}
	}
	if scanIdleInterval < scanInterval {
		scanIdleInterval = scanInterval
	}

	defaults := map[string]string{
		admin.SettingRateMarkupBps:              strconv.Itoa(cfg.RateMarkupBps),
		admin.SettingRateFixedOverrides:         string(overridesJSON),
		admin.SettingTelegramEnabled:            tgEnabled,
		admin.SettingTelegramBotTokenEnc:        tgEnc,
		admin.SettingTelegramChatID:             cfg.TelegramChatID,
		admin.SettingScannerIntervalSeconds:     strconv.Itoa(scanInterval),
		admin.SettingScannerIdleIntervalSeconds: strconv.Itoa(scanIdleInterval),
	}

	missing := make(map[string]string)
	for k, v := range defaults {
		if _, ok := existing[k]; !ok {
			missing[k] = v
		}
	}
	if len(missing) == 0 {
		return nil
	}
	return st.SetSystemSettings(ctx, missing)
}

func isPublicHTTPSURL(raw string) bool {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || !strings.EqualFold(u.Scheme, "https") {
		return false
	}
	host := strings.ToLower(u.Hostname())
	return host != "" && host != "localhost" && host != "127.0.0.1" && host != "::1"
}

func buildChainScanner(cc *domain.ChainConfig, masterKey []byte) (domain.ChainScanner, error) {
	if cc == nil || !cc.IsEnabled || len(cc.RPCURLs) == 0 {
		return nil, nil
	}
	switch cc.Family {
	case string(chain.FamilyTron):
		apiKey := ""
		if cc.APIKeyEnc != "" {
			plain, err := security.DecryptAESGCM(masterKey, cc.APIKeyEnc)
			if err != nil {
				return nil, fmt.Errorf("decrypt tron api key: %w", err)
			}
			apiKey = string(plain)
		}
		return tron.NewScanner(cc.RPCURLs, apiKey)
	case string(chain.FamilySolana):
		return solana.NewScanner(cc.RPCURLs)
	default:
		return evm.NewScanner(cc.ChainID, cc.RPCURLs)
	}
}
