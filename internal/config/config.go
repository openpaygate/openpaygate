package config

import (
	"bufio"
	"encoding/hex"
	"fmt"
	"os"
	"strconv"
	"strings"

	"github.com/shopspring/decimal"
)

const DefaultExampleMasterKeyHex = "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"

type Config struct {
	DeploymentMode      string
	HTTPAddr            string
	AppBaseURL          string
	MasterKey           []byte
	UsingExampleKey     bool
	DBDriver            string
	DBDSN               string
	TronRPCURLs         []string
	TronAPIKey          string
	SolanaRPCURLs       []string
	BSCRPCURLs          []string
	BaseRPCURLs         []string
	ETHRPCURLs          []string
	PolygonRPCURLs      []string
	ArbitrumRPCURLs     []string
	RateMarkupBps       int
	RateFixedOverrides  map[string]decimal.Decimal
	WebhookAllowHTTP    bool
	SessionCookieSecure bool
	TrustedProxy        bool
	MetricsToken        string
	TelegramBotToken           string
	TelegramChatID             string
	LogLevel                   string
	ScannerIntervalSeconds     int
	ScannerIdleIntervalSeconds int
	DemoMode                   bool
	DemoFaucetURL              string
	DemoResetHours             int
	DemoRateLimitRPM           int
	DemoWebhookReceiverEnabled bool
}

func Load() (*Config, error) {
	// Load .env if present in working directory without overriding existing environment variables.
	loadDotEnvIfPresent(".env")

	masterKeyHex := strings.TrimSpace(os.Getenv("APP_MASTER_KEY"))
	if masterKeyHex == "" {
		return nil, fmt.Errorf("APP_MASTER_KEY is required (64 hex chars / 32 bytes)")
	}
	masterKey, err := hex.DecodeString(masterKeyHex)
	if err != nil || len(masterKey) != 32 {
		return nil, fmt.Errorf("APP_MASTER_KEY must be a valid 64-character hex string (32 bytes)")
	}

	mode := getEnvDefault("DEPLOYMENT_MODE", "self_hosted")
	if mode != "self_hosted" && mode != "saas" {
		return nil, fmt.Errorf("invalid DEPLOYMENT_MODE %q: must be self_hosted or saas", mode)
	}

	driver := getEnvDefault("DB_DRIVER", "sqlite")
	if driver != "sqlite" && driver != "postgres" {
		return nil, fmt.Errorf("invalid DB_DRIVER %q: must be sqlite or postgres", driver)
	}

	rateMarkupBps := 0
	if raw := strings.TrimSpace(os.Getenv("RATE_MARKUP_BPS")); raw != "" {
		v, err := strconv.Atoi(raw)
		if err != nil || v < -5000 || v > 5000 {
			return nil, fmt.Errorf("invalid RATE_MARKUP_BPS %q: must be integer between -5000 and 5000", raw)
		}
		rateMarkupBps = v
	}
	rateOverrides, err := parseRateOverrides(os.Getenv("RATE_FIXED_OVERRIDES"))
	if err != nil {
		return nil, err
	}

	demoMode := strings.EqualFold(os.Getenv("DEMO_MODE"), "true")

	scannerIntervalSeconds := 4
	if raw := strings.TrimSpace(os.Getenv("SCANNER_INTERVAL_SECONDS")); raw != "" {
		v, err := strconv.Atoi(raw)
		if err != nil || v < 1 || v > 60 {
			return nil, fmt.Errorf("invalid SCANNER_INTERVAL_SECONDS %q: must be integer between 1 and 60", raw)
		}
		scannerIntervalSeconds = v
	}

	scannerIdleIntervalSeconds := 15
	if demoMode {
		scannerIdleIntervalSeconds = scannerIntervalSeconds
	}
	if raw := strings.TrimSpace(os.Getenv("SCANNER_IDLE_INTERVAL_SECONDS")); raw != "" {
		v, err := strconv.Atoi(raw)
		if err != nil || v < 1 || v > 300 {
			return nil, fmt.Errorf("invalid SCANNER_IDLE_INTERVAL_SECONDS %q: must be integer between 1 and 300", raw)
		}
		scannerIdleIntervalSeconds = v
	}
	if scannerIdleIntervalSeconds < scannerIntervalSeconds {
		scannerIdleIntervalSeconds = scannerIntervalSeconds
	}

	demoResetHours := 6
	if raw := strings.TrimSpace(os.Getenv("DEMO_RESET_HOURS")); raw != "" {
		if v, err := strconv.Atoi(raw); err == nil && v > 0 {
			demoResetHours = v
		}
	}
	demoRateLimitRPM := 10
	if raw := strings.TrimSpace(os.Getenv("DEMO_RATE_LIMIT_RPM")); raw != "" {
		if v, err := strconv.Atoi(raw); err == nil && v > 0 {
			demoRateLimitRPM = v
		}
	}

	appBaseURL := strings.TrimRight(strings.TrimSpace(os.Getenv("APP_BASE_URL")), "/")
	if appBaseURL == "" {
		if domain := strings.TrimRight(strings.TrimSpace(os.Getenv("APP_DOMAIN")), "/"); domain != "" {
			if strings.HasPrefix(strings.ToLower(domain), "http://") || strings.HasPrefix(strings.ToLower(domain), "https://") {
				appBaseURL = domain
			} else {
				appBaseURL = "https://" + domain
			}
		} else {
			appBaseURL = "http://localhost:8080"
		}
	}

	sessionCookieSecure := strings.HasPrefix(strings.ToLower(appBaseURL), "https://")
	if rawSecure := strings.TrimSpace(os.Getenv("SESSION_COOKIE_SECURE")); rawSecure != "" {
		switch {
		case strings.EqualFold(rawSecure, "true"):
			sessionCookieSecure = true
		case strings.EqualFold(rawSecure, "false"):
			sessionCookieSecure = false
		default:
			return nil, fmt.Errorf("invalid SESSION_COOKIE_SECURE %q: must be true or false", rawSecure)
		}
	}

	return &Config{
		DeploymentMode:      mode,
		HTTPAddr:            getEnvDefault("HTTP_ADDR", ":8080"),
		AppBaseURL:          appBaseURL,
		MasterKey:           masterKey,
		UsingExampleKey:     strings.EqualFold(masterKeyHex, DefaultExampleMasterKeyHex),
		DBDriver:            driver,
		DBDSN:               getEnvDefault("DB_DSN", "./data/openpaygate.db"),
		TronRPCURLs:         splitCSV(os.Getenv("TRON_RPC_URLS")),
		TronAPIKey:          strings.TrimSpace(os.Getenv("TRON_API_KEY")),
		SolanaRPCURLs:       splitCSV(os.Getenv("SOLANA_RPC_URLS")),
		BSCRPCURLs:          splitCSV(os.Getenv("BSC_RPC_URLS")),
		BaseRPCURLs:         splitCSV(os.Getenv("BASE_RPC_URLS")),
		ETHRPCURLs:          splitCSV(os.Getenv("ETH_RPC_URLS")),
		PolygonRPCURLs:      splitCSV(os.Getenv("POLYGON_RPC_URLS")),
		ArbitrumRPCURLs:     splitCSV(os.Getenv("ARBITRUM_RPC_URLS")),
		RateMarkupBps:       rateMarkupBps,
		RateFixedOverrides:  rateOverrides,
		WebhookAllowHTTP:    strings.EqualFold(os.Getenv("WEBHOOK_ALLOW_HTTP"), "true"),
		SessionCookieSecure: sessionCookieSecure,
		TrustedProxy:        strings.EqualFold(os.Getenv("TRUSTED_PROXY"), "true"),
		MetricsToken:        strings.TrimSpace(os.Getenv("METRICS_TOKEN")),
		TelegramBotToken:           strings.TrimSpace(os.Getenv("TELEGRAM_BOT_TOKEN")),
		TelegramChatID:             strings.TrimSpace(os.Getenv("TELEGRAM_CHAT_ID")),
		LogLevel:                   getEnvDefault("LOG_LEVEL", "info"),
		ScannerIntervalSeconds:     scannerIntervalSeconds,
		ScannerIdleIntervalSeconds: scannerIdleIntervalSeconds,
		DemoMode:                   demoMode,
		DemoFaucetURL:              strings.TrimRight(getEnvDefault("DEMO_FAUCET_URL", "http://faucet:8546"), "/"),
		DemoResetHours:             demoResetHours,
		DemoRateLimitRPM:           demoRateLimitRPM,
		DemoWebhookReceiverEnabled: !strings.EqualFold(os.Getenv("DEMO_WEBHOOK_RECEIVER_ENABLED"), "false"),
	}, nil
}

func parseRateOverrides(raw string) (map[string]decimal.Decimal, error) {
	if strings.TrimSpace(raw) == "" {
		return nil, nil
	}
	out := make(map[string]decimal.Decimal)
	for _, entry := range strings.Split(raw, ",") {
		entry = strings.TrimSpace(entry)
		if entry == "" {
			continue
		}
		parts := strings.SplitN(entry, "=", 2)
		if len(parts) != 2 {
			return nil, fmt.Errorf("invalid RATE_FIXED_OVERRIDES entry %q (expected CODE=RATE, e.g. CNY=7.30)", entry)
		}
		code := strings.ToUpper(strings.TrimSpace(parts[0]))
		val, err := decimal.NewFromString(strings.TrimSpace(parts[1]))
		if err != nil || val.LessThanOrEqual(decimal.Zero) {
			return nil, fmt.Errorf("invalid RATE_FIXED_OVERRIDES rate for %s: %q", code, parts[1])
		}
		out[code] = val
	}
	return out, nil
}

func loadDotEnvIfPresent(path string) {
	f, err := os.Open(path)
	if err != nil {
		return
	}
	defer f.Close()

	scanner := bufio.NewScanner(f)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		if strings.HasPrefix(line, "export ") {
			line = strings.TrimSpace(strings.TrimPrefix(line, "export "))
		}
		idx := strings.IndexByte(line, '=')
		if idx <= 0 {
			continue
		}
		key := strings.TrimSpace(line[:idx])
		val := strings.TrimSpace(line[idx+1:])
		if len(val) >= 2 && ((val[0] == '"' && val[len(val)-1] == '"') || (val[0] == '\'' && val[len(val)-1] == '\'')) {
			val = val[1 : len(val)-1]
		}
		if _, exists := os.LookupEnv(key); !exists {
			_ = os.Setenv(key, val)
		}
	}
}

func getEnvDefault(key, def string) string {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		return v
	}
	return def
}

func splitCSV(v string) []string {
	if strings.TrimSpace(v) == "" {
		return nil
	}
	parts := strings.Split(v, ",")
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		if s := strings.TrimSpace(p); s != "" {
			out = append(out, s)
		}
	}
	return out
}
