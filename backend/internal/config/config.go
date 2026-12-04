package config

import (
	"errors"
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"
)

// Config holds all runtime settings for the backend service.
type Config struct {
	AppEnv              string
	ServerAddr          string
	ReadTimeout         time.Duration
	ReadHeaderTimeout   time.Duration
	WriteTimeout        time.Duration
	IdleTimeout         time.Duration
	ShutdownTimeout     time.Duration
	MaxBodyBytes        int64
	TrustedProxies      []string
	AllowedOrigins      []string
	DatabaseURL         string
	DBMaxConns          int32
	DBMinConns          int32
	DBConnectRetries    int
	DBConnectRetryDelay time.Duration
	JWTSecret           string
	JWTIssuer           string
	JWTAudience         string
	AccessTokenTTL      time.Duration
	RefreshTokenTTL     time.Duration
	InternalAPIKey      string
	MLServiceURL        string
	MLRequestTimeout    time.Duration
	DefaultHorizonDays  int
	AllowedHorizonDays  []int
	MaxAnalyzedFlights  int
	AuthRateLimitRPS    float64
	AuthRateLimitBurst  int
	APIRateLimitRPS     float64
	APIRateLimitBurst   int
}

// Load reads configuration from environment variables and validates security invariants.
func Load() (Config, error) {
	cfg := Config{
		AppEnv:              getEnv("APP_ENV", "development"),
		ServerAddr:          getEnv("SERVER_ADDR", ":8080"),
		ReadTimeout:         getEnvDuration("HTTP_READ_TIMEOUT", 10*time.Second),
		ReadHeaderTimeout:   getEnvDuration("HTTP_READ_HEADER_TIMEOUT", 5*time.Second),
		WriteTimeout:        getEnvDuration("HTTP_WRITE_TIMEOUT", 15*time.Second),
		IdleTimeout:         getEnvDuration("HTTP_IDLE_TIMEOUT", 60*time.Second),
		ShutdownTimeout:     getEnvDuration("SHUTDOWN_TIMEOUT", 10*time.Second),
		MaxBodyBytes:        getEnvInt64("MAX_BODY_BYTES", 1<<20), // 1 MiB
		TrustedProxies:      getEnvCSV("TRUSTED_PROXIES", nil),
		AllowedOrigins:      getEnvCSV("ALLOWED_ORIGINS", []string{"http://localhost:3000", "http://localhost:5173"}),
		DatabaseURL:         os.Getenv("DATABASE_URL"),
		DBMaxConns:          int32(getEnvInt("DB_MAX_CONNS", 15)),
		DBMinConns:          int32(getEnvInt("DB_MIN_CONNS", 2)),
		DBConnectRetries:    getEnvInt("DB_CONNECT_RETRIES", 10),
		DBConnectRetryDelay: getEnvDuration("DB_CONNECT_RETRY_DELAY", 2*time.Second),
		JWTSecret:           os.Getenv("JWT_SECRET"),
		JWTIssuer:           getEnv("JWT_ISSUER", "prices-drop-prediction-api"),
		JWTAudience:         getEnv("JWT_AUDIENCE", "prices-drop-prediction-ui"),
		AccessTokenTTL:      getEnvDuration("ACCESS_TOKEN_TTL", 15*time.Minute),
		RefreshTokenTTL:     getEnvDuration("REFRESH_TOKEN_TTL", 7*24*time.Hour),
		InternalAPIKey:      os.Getenv("INTERNAL_API_KEY"),
		MLServiceURL:        strings.TrimRight(os.Getenv("ML_SERVICE_URL"), "/"),
		MLRequestTimeout:    getEnvDuration("ML_REQUEST_TIMEOUT", 5*time.Second),
		DefaultHorizonDays:  getEnvInt("DEFAULT_HORIZON_DAYS", 60),
		AllowedHorizonDays:  getEnvIntCSV("ALLOWED_HORIZON_DAYS", []int{7, 14, 30, 60}),
		MaxAnalyzedFlights:  getEnvInt("MAX_ANALYZED_FLIGHTS", 5),
		AuthRateLimitRPS:    getEnvFloat("AUTH_RATE_LIMIT_RPS", 1.0),
		AuthRateLimitBurst:  getEnvInt("AUTH_RATE_LIMIT_BURST", 10),
		APIRateLimitRPS:     getEnvFloat("API_RATE_LIMIT_RPS", 10.0),
		APIRateLimitBurst:   getEnvInt("API_RATE_LIMIT_BURST", 30),
	}

	if err := cfg.Validate(); err != nil {
		return Config{}, err
	}
	return cfg, nil
}

// Validate enforces required secrets and safe bounds.
func (c Config) Validate() error {
	if c.DatabaseURL == "" {
		return errors.New("DATABASE_URL is required")
	}
	if len(c.JWTSecret) < 32 {
		return errors.New("JWT_SECRET must be at least 32 characters long")
	}
	if c.AppEnv == "production" && c.InternalAPIKey == "" {
		return errors.New("INTERNAL_API_KEY is required in production")
	}
	if c.InternalAPIKey != "" && len(c.InternalAPIKey) < 24 {
		return errors.New("INTERNAL_API_KEY must be at least 24 characters long")
	}
	if c.MaxAnalyzedFlights < 1 || c.MaxAnalyzedFlights > 5 {
		return fmt.Errorf("MAX_ANALYZED_FLIGHTS must be between 1 and 5 in MVP, got %d", c.MaxAnalyzedFlights)
	}
	if c.DefaultHorizonDays != 0 && (c.DefaultHorizonDays < 1 || c.DefaultHorizonDays > 365) {
		return fmt.Errorf("DEFAULT_HORIZON_DAYS must be between 1 and 365, got %d", c.DefaultHorizonDays)
	}
	for _, h := range c.AllowedHorizonDays {
		if h < 1 || h > 365 {
			return fmt.Errorf("ALLOWED_HORIZON_DAYS values must be between 1 and 365, got %d", h)
		}
	}
	if c.DefaultHorizonDays != 0 && len(c.AllowedHorizonDays) > 0 {
		found := false
		for _, h := range c.AllowedHorizonDays {
			found = found || h == c.DefaultHorizonDays
		}
		if !found {
			return fmt.Errorf("DEFAULT_HORIZON_DAYS=%d must be one of ALLOWED_HORIZON_DAYS %v", c.DefaultHorizonDays, c.AllowedHorizonDays)
		}
	}
	if c.AccessTokenTTL <= 0 || c.RefreshTokenTTL <= c.AccessTokenTTL {
		return errors.New("token TTLs are invalid: REFRESH_TOKEN_TTL must exceed ACCESS_TOKEN_TTL")
	}
	if c.MaxBodyBytes <= 0 {
		return errors.New("MAX_BODY_BYTES must be positive")
	}
	return nil
}

func getEnv(key, fallback string) string {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		return v
	}
	return fallback
}

func getEnvInt(key string, fallback int) int {
	v := strings.TrimSpace(os.Getenv(key))
	if v == "" {
		return fallback
	}
	n, err := strconv.Atoi(v)
	if err != nil {
		return fallback
	}
	return n
}

func getEnvInt64(key string, fallback int64) int64 {
	v := strings.TrimSpace(os.Getenv(key))
	if v == "" {
		return fallback
	}
	n, err := strconv.ParseInt(v, 10, 64)
	if err != nil {
		return fallback
	}
	return n
}

func getEnvFloat(key string, fallback float64) float64 {
	v := strings.TrimSpace(os.Getenv(key))
	if v == "" {
		return fallback
	}
	f, err := strconv.ParseFloat(v, 64)
	if err != nil {
		return fallback
	}
	return f
}

func getEnvDuration(key string, fallback time.Duration) time.Duration {
	v := strings.TrimSpace(os.Getenv(key))
	if v == "" {
		return fallback
	}
	d, err := time.ParseDuration(v)
	if err != nil {
		return fallback
	}
	return d
}

func getEnvIntCSV(key string, fallback []int) []int {
	parts := getEnvCSV(key, nil)
	if len(parts) == 0 {
		return fallback
	}
	out := make([]int, 0, len(parts))
	for _, p := range parts {
		n, err := strconv.Atoi(p)
		if err != nil {
			return fallback
		}
		out = append(out, n)
	}
	return out
}

func getEnvCSV(key string, fallback []string) []string {
	v := strings.TrimSpace(os.Getenv(key))
	if v == "" {
		return fallback
	}
	parts := strings.Split(v, ",")
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		if trimmed := strings.TrimSpace(p); trimmed != "" {
			out = append(out, trimmed)
		}
	}
	return out
}
