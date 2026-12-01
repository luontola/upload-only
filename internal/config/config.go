// Package config reads the app configuration from environment variables and the page config file.
package config

import "cmp"

// Config is the configuration from environment variables.
type Config struct {
	ListenAddr string
	ConfigFile string
}

// FromEnv reads the configuration with getenv (normally os.Getenv).
func FromEnv(getenv func(string) string) (*Config, error) {
	return &Config{
		ListenAddr: cmp.Or(getenv("LISTEN_ADDR"), ":8080"),
		ConfigFile: cmp.Or(getenv("CONFIG_FILE"), "./config.json"),
	}, nil
}
