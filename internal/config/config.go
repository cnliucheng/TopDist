package config

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

type Config struct {
	Addr         string
	DataDir      string
	BaseURL      string
	AdminUser    string
	AdminPass    string
	UploadToken  string
	RetainBuilds int
	Secret       []byte
	InstallTTL   int64 // seconds
	SessionTTL   int64 // seconds
	SecureCookie bool
}

func Load() (*Config, error) {
	retain := 0
	if raw := env("TOPDIST_RETAIN_BUILDS", ""); raw != "" {
		if n, err := strconv.Atoi(raw); err == nil && n > 0 {
			retain = n
		}
	}
	cfg := &Config{
		Addr:         env("TOPDIST_ADDR", ":8080"),
		DataDir:      env("TOPDIST_DATA", "./data"),
		BaseURL:      strings.TrimRight(env("TOPDIST_BASE_URL", "http://localhost:8080"), "/"),
		AdminUser:    env("TOPDIST_ADMIN_USER", "admin"),
		AdminPass:    env("TOPDIST_ADMIN_PASS", ""),
		UploadToken:  env("TOPDIST_UPLOAD_TOKEN", ""),
		RetainBuilds: retain,
		InstallTTL:   1800,
		SessionTTL:   86400,
	}
	cfg.SecureCookie = strings.HasPrefix(cfg.BaseURL, "https://")

	if err := os.MkdirAll(cfg.DataDir, 0o750); err != nil {
		return nil, fmt.Errorf("create data dir: %w", err)
	}
	for _, sub := range []string{"ipa", "icons"} {
		if err := os.MkdirAll(filepath.Join(cfg.DataDir, sub), 0o750); err != nil {
			return nil, fmt.Errorf("create %s dir: %w", sub, err)
		}
	}

	secret, err := loadOrCreateSecret(filepath.Join(cfg.DataDir, "secret.key"))
	if err != nil {
		return nil, err
	}
	cfg.Secret = secret

	if cfg.AdminPass == "" {
		generated, err := randomHex(12)
		if err != nil {
			return nil, err
		}
		cfg.AdminPass = generated
		fmt.Printf("[topdist] generated initial admin password: %s (change it in Settings)\n", generated)
	}
	return cfg, nil
}

func env(key, fallback string) string {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		return v
	}
	return fallback
}

func loadOrCreateSecret(path string) ([]byte, error) {
	if data, err := os.ReadFile(path); err == nil {
		trimmed := strings.TrimSpace(string(data))
		if len(trimmed) >= 32 {
			return []byte(trimmed), nil
		}
	}
	hexStr, err := randomHex(32)
	if err != nil {
		return nil, err
	}
	if err := os.WriteFile(path, []byte(hexStr), 0o600); err != nil {
		return nil, fmt.Errorf("write secret: %w", err)
	}
	return []byte(hexStr), nil
}

func randomHex(nBytes int) (string, error) {
	b := make([]byte, nBytes)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}
