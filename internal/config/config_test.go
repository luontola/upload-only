package config

import "testing"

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
}

func TestFromEnv(t *testing.T) {
	cfg, err := FromEnv(env(map[string]string{
		"LISTEN_ADDR": "127.0.0.1:9000",
		"CONFIG_FILE": "/data/config.json",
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
}
