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
		"ChunkSize:16777216 TrustedProxies:[] SetOpenDuration:1h0m0s IncompleteSetTimeout:6h0m0s " +
		"MailgunAPIBase:https://api.eu.mailgun.net MailgunDomain: MailgunAPIKey: NotifyFrom: NotifyTo: NotifyTime:08:00}"
	if got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
	if cfg.NotifyEnabled() {
		t.Error("NotifyEnabled: got true, want false")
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
		"MAILGUN_API_BASE":       "https://api.mailgun.net/",
		"MAILGUN_DOMAIN":         "mg.example.com",
		"MAILGUN_API_KEY":        "key-123",
		"NOTIFY_FROM":            "Upload Only <uploads@mg.example.com>",
		"NOTIFY_TO":              "owner@example.com",
		"NOTIFY_TIME":            "7:05",
	}))
	if err != nil {
		t.Fatal(err)
	}

	got := fmt.Sprintf("%+v", *cfg)
	want := "{ListenAddr:127.0.0.1:9000 DataDir:/data ConfigFile:/data/config.json MinFreeBytes:0 " +
		"ChunkSize:1024 TrustedProxies:[10.0.0.0/8 172.16.0.1/32] SetOpenDuration:30m0s IncompleteSetTimeout:1m30s " +
		"MailgunAPIBase:https://api.mailgun.net MailgunDomain:mg.example.com MailgunAPIKey:(secret) " +
		"NotifyFrom:Upload Only <uploads@mg.example.com> NotifyTo:owner@example.com NotifyTime:07:05}"
	if got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
	if !cfg.NotifyEnabled() || cfg.MailgunAPIKey != "key-123" {
		t.Errorf("NotifyEnabled: got %v, API key %q", cfg.NotifyEnabled(), string(cfg.MailgunAPIKey))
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
		{"NOTIFY_TIME", "8", `NOTIFY_TIME: "8" is not a time of day, e.g. 08:00`},
		{"NOTIFY_TIME", "24:00", `NOTIFY_TIME: "24:00" is not a time of day`},
		{"MAILGUN_DOMAIN", "mg.example.com", "MAILGUN_DOMAIN: set also MAILGUN_API_KEY, NOTIFY_FROM, NOTIFY_TO, or none of them"},
		{"NOTIFY_TO", "owner@example.com", "NOTIFY_TO: set also MAILGUN_API_KEY, MAILGUN_DOMAIN, NOTIFY_FROM, or none of them"},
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

func TestTimeOfDayOn(t *testing.T) {
	helsinki, err := time.LoadLocation("Europe/Helsinki")
	if err != nil {
		t.Fatal(err)
	}
	day := time.Date(2026, 3, 29, 23, 30, 0, 0, helsinki) // the clocks go forward at 03:00

	got := TimeOfDay{Hour: 8, Minute: 5}.On(day)

	if want := time.Date(2026, 3, 29, 8, 5, 0, 0, helsinki); !got.Equal(want) || got.Location() != helsinki {
		t.Errorf("got %v, want %v", got, want)
	}
}
