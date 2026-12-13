package config

import (
	"os"
	"testing"
)

func setupCleanConfigEnv(t *testing.T) {
	t.Helper()
	origWD, err := os.Getwd()
	if err != nil {
		t.Fatalf("getwd: %v", err)
	}
	if err := os.Chdir(t.TempDir()); err != nil {
		t.Fatalf("chdir temp dir: %v", err)
	}
	t.Cleanup(func() {
		_ = os.Chdir(origWD)
	})

	t.Setenv("APP_MASTER_KEY", DefaultExampleMasterKeyHex)
	t.Setenv("APP_BASE_URL", "")
	t.Setenv("APP_DOMAIN", "")
	t.Setenv("SESSION_COOKIE_SECURE", "")
	t.Setenv("DEMO_MODE", "")
	t.Setenv("SCANNER_INTERVAL_SECONDS", "")
	t.Setenv("SCANNER_IDLE_INTERVAL_SECONDS", "")
}

func TestLoad_ScannerIntervalDefaults(t *testing.T) {
	setupCleanConfigEnv(t)

	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load() unexpected error: %v", err)
	}
	if cfg.ScannerIntervalSeconds != 4 {
		t.Fatalf("ScannerIntervalSeconds = %d, want 4", cfg.ScannerIntervalSeconds)
	}
	if cfg.ScannerIdleIntervalSeconds != 15 {
		t.Fatalf("ScannerIdleIntervalSeconds = %d, want 15", cfg.ScannerIdleIntervalSeconds)
	}
}

func TestLoad_ScannerIntervalDemoFallback(t *testing.T) {
	t.Run("demo defaults match active interval", func(t *testing.T) {
		setupCleanConfigEnv(t)
		t.Setenv("DEMO_MODE", "true")

		cfg, err := Load()
		if err != nil {
			t.Fatalf("Load() unexpected error: %v", err)
		}
		if cfg.ScannerIntervalSeconds != 4 || cfg.ScannerIdleIntervalSeconds != 4 {
			t.Fatalf("got interval=%d idle=%d, want 4/4", cfg.ScannerIntervalSeconds, cfg.ScannerIdleIntervalSeconds)
		}
	})

	t.Run("demo custom active without idle matches active", func(t *testing.T) {
		setupCleanConfigEnv(t)
		t.Setenv("DEMO_MODE", "true")
		t.Setenv("SCANNER_INTERVAL_SECONDS", "2")

		cfg, err := Load()
		if err != nil {
			t.Fatalf("Load() unexpected error: %v", err)
		}
		if cfg.ScannerIntervalSeconds != 2 || cfg.ScannerIdleIntervalSeconds != 2 {
			t.Fatalf("got interval=%d idle=%d, want 2/2", cfg.ScannerIntervalSeconds, cfg.ScannerIdleIntervalSeconds)
		}
	})

	t.Run("demo explicit idle is respected", func(t *testing.T) {
		setupCleanConfigEnv(t)
		t.Setenv("DEMO_MODE", "true")
		t.Setenv("SCANNER_INTERVAL_SECONDS", "2")
		t.Setenv("SCANNER_IDLE_INTERVAL_SECONDS", "10")

		cfg, err := Load()
		if err != nil {
			t.Fatalf("Load() unexpected error: %v", err)
		}
		if cfg.ScannerIntervalSeconds != 2 || cfg.ScannerIdleIntervalSeconds != 10 {
			t.Fatalf("got interval=%d idle=%d, want 2/10", cfg.ScannerIntervalSeconds, cfg.ScannerIdleIntervalSeconds)
		}
	})
}

func TestLoad_ScannerIntervalCustomAndClamping(t *testing.T) {
	t.Run("custom valid values", func(t *testing.T) {
		setupCleanConfigEnv(t)
		t.Setenv("SCANNER_INTERVAL_SECONDS", "6")
		t.Setenv("SCANNER_IDLE_INTERVAL_SECONDS", "30")

		cfg, err := Load()
		if err != nil {
			t.Fatalf("Load() unexpected error: %v", err)
		}
		if cfg.ScannerIntervalSeconds != 6 || cfg.ScannerIdleIntervalSeconds != 30 {
			t.Fatalf("got interval=%d idle=%d, want 6/30", cfg.ScannerIntervalSeconds, cfg.ScannerIdleIntervalSeconds)
		}
	})

	t.Run("idle smaller than active is clamped", func(t *testing.T) {
		setupCleanConfigEnv(t)
		t.Setenv("SCANNER_INTERVAL_SECONDS", "20")
		t.Setenv("SCANNER_IDLE_INTERVAL_SECONDS", "10")

		cfg, err := Load()
		if err != nil {
			t.Fatalf("Load() unexpected error: %v", err)
		}
		if cfg.ScannerIntervalSeconds != 20 || cfg.ScannerIdleIntervalSeconds != 20 {
			t.Fatalf("got interval=%d idle=%d, want 20/20", cfg.ScannerIntervalSeconds, cfg.ScannerIdleIntervalSeconds)
		}
	})

	t.Run("active larger than default idle clamps default idle", func(t *testing.T) {
		setupCleanConfigEnv(t)
		t.Setenv("SCANNER_INTERVAL_SECONDS", "30")

		cfg, err := Load()
		if err != nil {
			t.Fatalf("Load() unexpected error: %v", err)
		}
		if cfg.ScannerIntervalSeconds != 30 || cfg.ScannerIdleIntervalSeconds != 30 {
			t.Fatalf("got interval=%d idle=%d, want 30/30", cfg.ScannerIntervalSeconds, cfg.ScannerIdleIntervalSeconds)
		}
	})
}

func TestLoad_ScannerIntervalValidation(t *testing.T) {
	invalidActive := []string{"0", "-1", "61", "abc"}
	for _, val := range invalidActive {
		t.Run("invalid active "+val, func(t *testing.T) {
			setupCleanConfigEnv(t)
			t.Setenv("SCANNER_INTERVAL_SECONDS", val)
			if _, err := Load(); err == nil {
				t.Fatalf("expected error for SCANNER_INTERVAL_SECONDS=%q", val)
			}
		})
	}

	invalidIdle := []string{"0", "-5", "301", "xyz"}
	for _, val := range invalidIdle {
		t.Run("invalid idle "+val, func(t *testing.T) {
			setupCleanConfigEnv(t)
			t.Setenv("SCANNER_IDLE_INTERVAL_SECONDS", val)
			if _, err := Load(); err == nil {
				t.Fatalf("expected error for SCANNER_IDLE_INTERVAL_SECONDS=%q", val)
			}
		})
	}
}

func TestLoad_AppBaseURLAndDomainDerivation(t *testing.T) {
	t.Run("defaults to localhost http when both unset", func(t *testing.T) {
		setupCleanConfigEnv(t)
		cfg, err := Load()
		if err != nil {
			t.Fatalf("Load() unexpected error: %v", err)
		}
		if cfg.AppBaseURL != "http://localhost:8080" {
			t.Fatalf("AppBaseURL = %q, want http://localhost:8080", cfg.AppBaseURL)
		}
	})

	t.Run("derives https URL from APP_DOMAIN when APP_BASE_URL unset", func(t *testing.T) {
		setupCleanConfigEnv(t)
		t.Setenv("APP_DOMAIN", "pay.example.com/")
		cfg, err := Load()
		if err != nil {
			t.Fatalf("Load() unexpected error: %v", err)
		}
		if cfg.AppBaseURL != "https://pay.example.com" {
			t.Fatalf("AppBaseURL = %q, want https://pay.example.com", cfg.AppBaseURL)
		}
	})

	t.Run("explicit APP_BASE_URL takes precedence over APP_DOMAIN", func(t *testing.T) {
		setupCleanConfigEnv(t)
		t.Setenv("APP_DOMAIN", "ignored.example.com")
		t.Setenv("APP_BASE_URL", "http://127.0.0.1:9090/")
		cfg, err := Load()
		if err != nil {
			t.Fatalf("Load() unexpected error: %v", err)
		}
		if cfg.AppBaseURL != "http://127.0.0.1:9090" {
			t.Fatalf("AppBaseURL = %q, want http://127.0.0.1:9090", cfg.AppBaseURL)
		}
	})
}

func TestLoad_SessionCookieSecureDerivation(t *testing.T) {
	t.Run("auto false for http APP_BASE_URL", func(t *testing.T) {
		setupCleanConfigEnv(t)
		t.Setenv("APP_BASE_URL", "http://localhost:8080")
		cfg, err := Load()
		if err != nil {
			t.Fatalf("Load() unexpected error: %v", err)
		}
		if cfg.SessionCookieSecure {
			t.Fatal("SessionCookieSecure = true, want false for http://")
		}
	})

	t.Run("auto true for https APP_BASE_URL or APP_DOMAIN", func(t *testing.T) {
		setupCleanConfigEnv(t)
		t.Setenv("APP_DOMAIN", "pay.example.com")
		cfg, err := Load()
		if err != nil {
			t.Fatalf("Load() unexpected error: %v", err)
		}
		if !cfg.SessionCookieSecure {
			t.Fatal("SessionCookieSecure = false, want true for https:// derived from APP_DOMAIN")
		}
	})

	t.Run("explicit override respected regardless of scheme", func(t *testing.T) {
		setupCleanConfigEnv(t)
		t.Setenv("APP_BASE_URL", "http://localhost:8080")
		t.Setenv("SESSION_COOKIE_SECURE", "true")
		cfg, err := Load()
		if err != nil {
			t.Fatalf("Load() unexpected error: %v", err)
		}
		if !cfg.SessionCookieSecure {
			t.Fatal("SessionCookieSecure = false, want explicit true")
		}

		setupCleanConfigEnv(t)
		t.Setenv("APP_BASE_URL", "https://pay.example.com")
		t.Setenv("SESSION_COOKIE_SECURE", "false")
		cfg, err = Load()
		if err != nil {
			t.Fatalf("Load() unexpected error: %v", err)
		}
		if cfg.SessionCookieSecure {
			t.Fatal("SessionCookieSecure = true, want explicit false")
		}
	})

	t.Run("invalid SESSION_COOKIE_SECURE returns error", func(t *testing.T) {
		setupCleanConfigEnv(t)
		t.Setenv("SESSION_COOKIE_SECURE", "maybe")
		if _, err := Load(); err == nil {
			t.Fatal("expected error for invalid SESSION_COOKIE_SECURE")
		}
	})
}
