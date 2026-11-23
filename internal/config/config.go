package config

import (
	"crypto/sha256"
	"encoding/hex"
	"flag"
	"os"
	"strconv"
	"time"
)

// Config holds the runtime configuration for the Database Manager application.
type Config struct {
	Host            string
	Port            string
	EnvMode         string // "debug" or "release"
	AppDBPath       string
	DemoDBPath      string
	EncryptionKey   string // 32-byte hex or passphrase derived to 32 bytes
	AuthUser        string // Optional Basic Auth username
	AuthPassword    string // Optional Basic Auth password
	DefaultPageSize int
	MaxQueryRows    int
	IdleTimeout     time.Duration
	QueryTimeout    time.Duration
}

// Load parses environment variables and command-line flags.
func Load() *Config {
	cfg := &Config{
		Host:            getEnv("DBM_HOST", getEnv("APP_HOST", "0.0.0.0")),
		Port:            getEnv("DBM_PORT", getEnv("PORT", getEnv("APP_PORT", "8080"))),
		EnvMode:         getEnv("GIN_MODE", "release"),
		AppDBPath:       getEnv("DBM_APP_DB", getEnv("APP_DB_PATH", "./data/app.db")),
		DemoDBPath:      getEnv("DBM_DEMO_DB", getEnv("APP_DEMO_DB_PATH", "./data/demo_store.db")),
		EncryptionKey:   getEnv("DBM_SECRET_KEY", "heidisql-web-default-secret-key-2026"),
		AuthUser:        getEnv("DBM_AUTH_USER", ""),
		AuthPassword:    getEnv("DBM_AUTH_PASSWORD", ""),
		DefaultPageSize: getEnvInt("DBM_PAGE_SIZE", 100),
		MaxQueryRows:    getEnvInt("DBM_MAX_QUERY_ROWS", 1000),
		IdleTimeout:     time.Duration(getEnvInt("DBM_IDLE_TIMEOUT_MIN", 30)) * time.Minute,
		QueryTimeout:    time.Duration(getEnvInt("DBM_QUERY_TIMEOUT_SEC", 60)) * time.Second,
	}

	if !flag.Parsed() {
		flag.StringVar(&cfg.Host, "host", cfg.Host, "HTTP server bind host")
		flag.StringVar(&cfg.Port, "port", cfg.Port, "HTTP server port")
		flag.StringVar(&cfg.AppDBPath, "app-db", cfg.AppDBPath, "Path to internal SQLite state database")
		flag.StringVar(&cfg.EnvMode, "mode", cfg.EnvMode, "Gin mode (debug or release)")
		flag.Parse()
	}

	return cfg
}

// DerivedAESKey returns a deterministic 32-byte key for AES-256-GCM encryption.
func (c *Config) DerivedAESKey() []byte {
	sum := sha256.Sum256([]byte(c.EncryptionKey))
	return sum[:]
}

// DerivedKeyHex returns the hex representation of the derived 32-byte key.
func (c *Config) DerivedKeyHex() string {
	return hex.EncodeToString(c.DerivedAESKey())
}

func getEnv(key, fallback string) string {
	if val, ok := os.LookupEnv(key); ok && val != "" {
		return val
	}
	return fallback
}

func getEnvInt(key string, fallback int) int {
	if val, ok := os.LookupEnv(key); ok && val != "" {
		if n, err := strconv.Atoi(val); err == nil && n > 0 {
			return n
		}
	}
	return fallback
}
