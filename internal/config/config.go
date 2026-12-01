// Package config reads the app configuration from environment variables and the page config file.
package config

import (
	"cmp"
	"fmt"

	"github.com/luontola/upload-only/internal/proxy"
)

// Config is the configuration from environment variables.
type Config struct {
	ListenAddr     string
	ConfigFile     string
	TrustedProxies proxy.Trusted
}

// FromEnv reads the configuration with getenv (normally os.Getenv).
func FromEnv(getenv func(string) string) (*Config, error) {
	trustedProxies, err := proxy.Parse(getenv("TRUSTED_PROXIES"))
	if err != nil {
		return nil, fmt.Errorf("TRUSTED_PROXIES: %w", err)
	}
	return &Config{
		ListenAddr:     cmp.Or(getenv("LISTEN_ADDR"), ":8080"),
		ConfigFile:     cmp.Or(getenv("CONFIG_FILE"), "./config.json"),
		TrustedProxies: trustedProxies,
	}, nil
}
