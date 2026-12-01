package config

import (
	"fmt"
	"strings"
	"testing"
	"time"
)

func env(vars map[string]string) func(string) string {
	return func(key string) string { return vars[key] }
}

func TestFromEnvDefaults(t *testing.T) {
	cfg, err := FromEnv(env(nil))
	if err != nil {
		t.Fatal(err)
	}

	got := fmt.Sprintf("%+v", *cfg)
	want := "{ListenAddr::8080 DataDir:./tmp/data ConfigFile:./config.json MinFreeBytes:10000000000 " +
		"ChunkSize:16777216 TrustedProxies:[] SetOpenDuration:1h0m0s IncompleteSetTimeout:6h0m0s}"
	if got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
}

func TestFromEnv(t *testing.T) {
	cfg, err := FromEnv(env(map[string]string{
		"LISTEN_ADDR":            "127.0.0.1:9000",
		"DATA_DIR":               "/data",
		"CONFIG_FILE":            "/data/config.json",
		"MIN_FREE_BYTES":         "0",
		"CHUNK_SIZE":             "1024",
		"TRUSTED_PROXIES":        "10.0.0.0/8,172.16.0.1",
		"SET_OPEN_DURATION":      "30m",
		"INCOMPLETE_SET_TIMEOUT": "90s",
	}))
	if err != nil {
		t.Fatal(err)
	}

	got := fmt.Sprintf("%+v", *cfg)
	want := "{ListenAddr:127.0.0.1:9000 DataDir:/data ConfigFile:/data/config.json MinFreeBytes:0 " +
		"ChunkSize:1024 TrustedProxies:[10.0.0.0/8 172.16.0.1/32] SetOpenDuration:30m0s IncompleteSetTimeout:1m30s}"
	if got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
	if cfg.IncompleteSetTimeout != 90*time.Second {
		t.Errorf("IncompleteSetTimeout: got %v", cfg.IncompleteSetTimeout)
	}
}

func TestFromEnvErrors(t *testing.T) {
	tests := []struct {
		key, value, wantErr string
	}{
		{"TRUSTED_PROXIES", "nope", "TRUSTED_PROXIES"},
		{"MIN_FREE_BYTES", "10GB", `MIN_FREE_BYTES: "10GB" is not an integer >= 0`},
		{"MIN_FREE_BYTES", "-1", `MIN_FREE_BYTES: "-1" is not an integer >= 0`},
		{"CHUNK_SIZE", "0", `CHUNK_SIZE: "0" is not an integer >= 1`},
		{"SET_OPEN_DURATION", "1 hour", `SET_OPEN_DURATION: "1 hour" is not a positive duration`},
		{"INCOMPLETE_SET_TIMEOUT", "0s", `INCOMPLETE_SET_TIMEOUT: "0s" is not a positive duration`},
	}
	for _, tt := range tests {
		t.Run(tt.key+"="+tt.value, func(t *testing.T) {
			_, err := FromEnv(env(map[string]string{tt.key: tt.value}))
			if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
				t.Errorf("got %v, want an error with %q", err, tt.wantErr)
			}
		})
	}
}

func TestFromEnvReportsAllErrors(t *testing.T) {
	_, err := FromEnv(env(map[string]string{"CHUNK_SIZE": "x", "SET_OPEN_DURATION": "y"}))
	if err == nil || !strings.Contains(err.Error(), "CHUNK_SIZE") || !strings.Contains(err.Error(), "SET_OPEN_DURATION") {
		t.Errorf("got %v, want errors for both variables", err)
	}
}
