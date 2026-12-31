package config

import (
	"fmt"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func env(vars map[string]string) func(string) string {
	return func(key string) string { return vars[key] }
}

func TestFromEnvDefaults(t *testing.T) {
	cfg, err := FromEnv(env(nil))
	require.NoError(t, err)

	actual := fmt.Sprintf("%+v", *cfg)
	expected := "{ListenAddr::8080 DataDir:./tmp/data ConfigFile:./config.json MinFreeBytes:10000000000 " +
		"ChunkSize:16777216 MaxFilesPerSet:1000 TrustedProxies:[] SetOpenDuration:1h0m0s IncompleteSetTimeout:6h0m0s " +
		"MailgunAPIBase:https://api.eu.mailgun.net MailgunDomain: MailgunAPIKey: NotifyFrom: NotifyTo: NotifyMinInterval:12h0m0s}"
	assert.Equal(t, expected, actual)
	assert.False(t, cfg.NotifyEnabled(), "NotifyEnabled")
}

func TestFromEnv(t *testing.T) {
	cfg, err := FromEnv(env(map[string]string{
		"LISTEN_ADDR":            "127.0.0.1:9000",
		"DATA_DIR":               "/data",
		"CONFIG_FILE":            "/data/config.json",
		"MIN_FREE_BYTES":         "0",
		"CHUNK_SIZE":             "1024",
		"MAX_FILES_PER_SET":      "50",
		"TRUSTED_PROXIES":        "10.0.0.0/8,172.16.0.1",
		"SET_OPEN_DURATION":      "30m",
		"INCOMPLETE_SET_TIMEOUT": "90s",
		"MAILGUN_API_BASE":       "https://api.mailgun.net/",
		"MAILGUN_DOMAIN":         "mg.example.com",
		"MAILGUN_API_KEY":        "key-123",
		"NOTIFY_FROM":            "Upload Only <uploads@mg.example.com>",
		"NOTIFY_TO":              "owner@example.com",
		"NOTIFY_MIN_INTERVAL":    "24h",
	}))
	require.NoError(t, err)

	actual := fmt.Sprintf("%+v", *cfg)
	expected := "{ListenAddr:127.0.0.1:9000 DataDir:/data ConfigFile:/data/config.json MinFreeBytes:0 " +
		"ChunkSize:1024 MaxFilesPerSet:50 TrustedProxies:[10.0.0.0/8 172.16.0.1/32] SetOpenDuration:30m0s IncompleteSetTimeout:1m30s " +
		"MailgunAPIBase:https://api.mailgun.net MailgunDomain:mg.example.com MailgunAPIKey:(secret) " +
		"NotifyFrom:Upload Only <uploads@mg.example.com> NotifyTo:owner@example.com NotifyMinInterval:24h0m0s}"
	assert.Equal(t, expected, actual)
	assert.True(t, cfg.NotifyEnabled(), "NotifyEnabled")
	assert.Equal(t, "key-123", string(cfg.MailgunAPIKey), "API key")
	assert.Equal(t, 90*time.Second, cfg.IncompleteSetTimeout, "IncompleteSetTimeout")
}

func TestFromEnvErrors(t *testing.T) {
	tests := []struct {
		key, value, expectedErr string
	}{
		{"TRUSTED_PROXIES", "nope", "TRUSTED_PROXIES"},
		{"MIN_FREE_BYTES", "10GB", `MIN_FREE_BYTES: "10GB" is not an integer >= 0`},
		{"MIN_FREE_BYTES", "-1", `MIN_FREE_BYTES: "-1" is not an integer >= 0`},
		{"CHUNK_SIZE", "0", `CHUNK_SIZE: "0" is not an integer >= 1`},
		{"MAX_FILES_PER_SET", "0", `MAX_FILES_PER_SET: "0" is not an integer >= 1`},
		{"SET_OPEN_DURATION", "1 hour", `SET_OPEN_DURATION: "1 hour" is not a positive duration`},
		{"INCOMPLETE_SET_TIMEOUT", "0s", `INCOMPLETE_SET_TIMEOUT: "0s" is not a positive duration`},
		{"NOTIFY_MIN_INTERVAL", "1 day", `NOTIFY_MIN_INTERVAL: "1 day" is not a positive duration`},
		{"MAILGUN_DOMAIN", "mg.example.com", "MAILGUN_DOMAIN: set also MAILGUN_API_KEY, NOTIFY_FROM, NOTIFY_TO, or none of them"},
		{"NOTIFY_TO", "owner@example.com", "NOTIFY_TO: set also MAILGUN_API_KEY, MAILGUN_DOMAIN, NOTIFY_FROM, or none of them"},
	}
	for _, tt := range tests {
		t.Run(tt.key+"="+tt.value, func(t *testing.T) {
			_, err := FromEnv(env(map[string]string{tt.key: tt.value}))
			assert.ErrorContains(t, err, tt.expectedErr)
		})
	}
}

func TestFromEnvReportsAllErrors(t *testing.T) {
	_, err := FromEnv(env(map[string]string{"CHUNK_SIZE": "x", "SET_OPEN_DURATION": "y"}))
	require.Error(t, err)
	assert.ErrorContains(t, err, "CHUNK_SIZE")
	assert.ErrorContains(t, err, "SET_OPEN_DURATION")
}
