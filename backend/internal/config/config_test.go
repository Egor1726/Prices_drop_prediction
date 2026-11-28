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
