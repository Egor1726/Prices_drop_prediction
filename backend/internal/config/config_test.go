package config

import (
	"testing"
	"time"
)

func validBaseConfig() Config {
	return Config{
		AppEnv:             "development",
		ServerAddr:         ":8080",
		MaxBodyBytes:       1 << 20,
		DatabaseURL:        "postgres://user:pass@localhost:5432/db?sslmode=disable",
		JWTSecret:          "0123456789abcdef0123456789abcdef",
		AccessTokenTTL:     15 * time.Minute,
		RefreshTokenTTL:    24 * time.Hour,
		MaxAnalyzedFlights: 5,
	}
}

func TestConfigValidate(t *testing.T) {
	t.Run("valid development config", func(t *testing.T) {
		cfg := validBaseConfig()
		if err := cfg.Validate(); err != nil {
			t.Fatalf("expected valid config, got: %v", err)
		}
	})

	t.Run("rejects short jwt secret", func(t *testing.T) {
		cfg := validBaseConfig()
		cfg.JWTSecret = "too-short"
		if err := cfg.Validate(); err == nil {
			t.Fatal("expected error for short jwt secret")
		}
	})

	t.Run("enforces mvp max 5 flights", func(t *testing.T) {
		for _, bad := range []int{0, -1, 6, 10} {
			cfg := validBaseConfig()
			cfg.MaxAnalyzedFlights = bad
			if err := cfg.Validate(); err == nil {
				t.Fatalf("expected error for MaxAnalyzedFlights=%d", bad)
			}
		}
	})

	t.Run("requires internal api key in production", func(t *testing.T) {
		cfg := validBaseConfig()
		cfg.AppEnv = "production"
		cfg.InternalAPIKey = ""
		if err := cfg.Validate(); err == nil {
			t.Fatal("expected error when INTERNAL_API_KEY is empty in production")
		}
		cfg.InternalAPIKey = "123456789012345678901234"
		if err := cfg.Validate(); err != nil {
			t.Fatalf("expected valid production config, got: %v", err)
		}
	})

	t.Run("validates default horizon days bounds", func(t *testing.T) {
		cfg := validBaseConfig()
		cfg.DefaultHorizonDays = 7
		if err := cfg.Validate(); err != nil {
			t.Fatalf("expected valid 7-day horizon, got: %v", err)
		}
		cfg.DefaultHorizonDays = 400
		if err := cfg.Validate(); err == nil {
			t.Fatal("expected error for DefaultHorizonDays > 365")
		}
	})
}

func TestAllowedHorizons(t *testing.T) {
	t.Run("default horizon must have a model", func(t *testing.T) {
		cfg := validBaseConfig()
		cfg.AllowedHorizonDays = []int{7, 14, 30, 60}
		cfg.DefaultHorizonDays = 90
		if err := cfg.Validate(); err == nil {
			t.Fatal("expected error: DEFAULT_HORIZON_DAYS is not in ALLOWED_HORIZON_DAYS")
		}
		cfg.DefaultHorizonDays = 30
		if err := cfg.Validate(); err != nil {
			t.Fatalf("expected valid config, got: %v", err)
		}
	})

	t.Run("rejects out-of-range horizons", func(t *testing.T) {
		cfg := validBaseConfig()
		cfg.AllowedHorizonDays = []int{7, 400}
		if err := cfg.Validate(); err == nil {
			t.Fatal("expected error for horizon 400")
		}
	})

	t.Run("parses ALLOWED_HORIZON_DAYS from the environment", func(t *testing.T) {
		t.Setenv("DATABASE_URL", "postgres://u:p@localhost:5432/db")
		t.Setenv("JWT_SECRET", "0123456789abcdef0123456789abcdef")
		cfg, err := Load()
		if err != nil {
			t.Fatalf("load: %v", err)
		}
		if len(cfg.AllowedHorizonDays) != 4 || cfg.AllowedHorizonDays[0] != 7 || cfg.AllowedHorizonDays[3] != 60 {
			t.Fatalf("expected default 7,14,30,60, got %v", cfg.AllowedHorizonDays)
		}
		t.Setenv("ALLOWED_HORIZON_DAYS", "7, 30")
		t.Setenv("DEFAULT_HORIZON_DAYS", "30")
		cfg, err = Load()
		if err != nil || len(cfg.AllowedHorizonDays) != 2 {
			t.Fatalf("expected [7 30], got %v (err %v)", cfg.AllowedHorizonDays, err)
		}
	})
}
