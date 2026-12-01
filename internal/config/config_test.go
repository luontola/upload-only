package config

import (
	"fmt"
	"strings"
	"testing"
)

func env(vars map[string]string) func(string) string {
	return func(key string) string { return vars[key] }
}

func TestFromEnvDefaults(t *testing.T) {
	cfg, err := FromEnv(env(nil))
	if err != nil {
		t.Fatal(err)
	}
	if cfg.ListenAddr != ":8080" {
		t.Errorf("ListenAddr: got %q", cfg.ListenAddr)
	}
	if cfg.ConfigFile != "./config.json" {
		t.Errorf("ConfigFile: got %q", cfg.ConfigFile)
	}
	if len(cfg.TrustedProxies) != 0 {
		t.Errorf("TrustedProxies: got %v", cfg.TrustedProxies)
	}
}

func TestFromEnv(t *testing.T) {
	cfg, err := FromEnv(env(map[string]string{
		"LISTEN_ADDR":     "127.0.0.1:9000",
		"CONFIG_FILE":     "/data/config.json",
		"TRUSTED_PROXIES": "10.0.0.0/8,172.16.0.1",
	}))
	if err != nil {
		t.Fatal(err)
	}
	if cfg.ListenAddr != "127.0.0.1:9000" {
		t.Errorf("ListenAddr: got %q", cfg.ListenAddr)
	}
	if cfg.ConfigFile != "/data/config.json" {
		t.Errorf("ConfigFile: got %q", cfg.ConfigFile)
	}
	if fmt.Sprint(cfg.TrustedProxies) != "[10.0.0.0/8 172.16.0.1/32]" {
		t.Errorf("TrustedProxies: got %v", cfg.TrustedProxies)
	}
}

func TestFromEnvInvalidTrustedProxies(t *testing.T) {
	_, err := FromEnv(env(map[string]string{"TRUSTED_PROXIES": "nope"}))
	if err == nil || !strings.Contains(err.Error(), "TRUSTED_PROXIES") {
		t.Errorf("got %v, want an error about TRUSTED_PROXIES", err)
	}
}
