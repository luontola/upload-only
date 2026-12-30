// Package config reads the app configuration from environment variables and the page config file.
package config

import (
	"cmp"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/luontola/upload-only/internal/proxy"
)

// Config is the configuration from environment variables.
type Config struct {
	ListenAddr     string
	DataDir        string
	ConfigFile     string
	MinFreeBytes   int64
	ChunkSize      int64
	TrustedProxies proxy.Trusted
	// SetOpenDuration is how long a set with only complete files accepts more files after its last activity.
	SetOpenDuration time.Duration
	// IncompleteSetTimeout is how long a set with incomplete files stays open after its last activity.
	IncompleteSetTimeout time.Duration

	// The daily notification email. It is sent only if NotifyEnabled.
	MailgunAPIBase string
	MailgunDomain  string
	MailgunAPIKey  Secret
	NotifyFrom     string
	NotifyTo       string
	NotifyTime     TimeOfDay
}

// NotifyEnabled tells whether the daily notification email is configured.
func (c *Config) NotifyEnabled() bool {
	return c.MailgunDomain != ""
}

// Secret is a value that must not be in the logs. fmt shows it as "(secret)".
type Secret string

func (s Secret) String() string {
	if s == "" {
		return ""
	}
	return "(secret)"
}

// TimeOfDay is a time on the clock, e.g. 08:00.
type TimeOfDay struct {
	Hour, Minute int
}

func (t TimeOfDay) String() string {
	return fmt.Sprintf("%02d:%02d", t.Hour, t.Minute)
}

// On returns the time of day on the date of day, in the time zone of day.
func (t TimeOfDay) On(day time.Time) time.Time {
	y, m, d := day.Date()
	return time.Date(y, m, d, t.Hour, t.Minute, 0, 0, day.Location())
}

// FromEnv reads the configuration with getenv (normally os.Getenv).
func FromEnv(getenv func(string) string) (*Config, error) {
	p := parser{getenv: getenv}
	cfg := &Config{
		ListenAddr:           cmp.Or(getenv("LISTEN_ADDR"), ":8080"),
		DataDir:              cmp.Or(getenv("DATA_DIR"), "./tmp/data"),
		ConfigFile:           cmp.Or(getenv("CONFIG_FILE"), "./config.json"),
		MinFreeBytes:         p.int64("MIN_FREE_BYTES", 10_000_000_000, 0),
		ChunkSize:            p.int64("CHUNK_SIZE", 16*1024*1024, 1),
		TrustedProxies:       p.trustedProxies("TRUSTED_PROXIES"),
		SetOpenDuration:      p.duration("SET_OPEN_DURATION", time.Hour),
		IncompleteSetTimeout: p.duration("INCOMPLETE_SET_TIMEOUT", 6*time.Hour),
		MailgunAPIBase:       strings.TrimSuffix(cmp.Or(getenv("MAILGUN_API_BASE"), "https://api.eu.mailgun.net"), "/"),
		MailgunDomain:        getenv("MAILGUN_DOMAIN"),
		MailgunAPIKey:        Secret(getenv("MAILGUN_API_KEY")),
		NotifyFrom:           getenv("NOTIFY_FROM"),
		NotifyTo:             getenv("NOTIFY_TO"),
		NotifyTime:           p.timeOfDay("NOTIFY_TIME", TimeOfDay{Hour: 8}),
	}
	p.allOrNone(map[string]string{
		"MAILGUN_DOMAIN":  cfg.MailgunDomain,
		"MAILGUN_API_KEY": string(cfg.MailgunAPIKey),
		"NOTIFY_FROM":     cfg.NotifyFrom,
		"NOTIFY_TO":       cfg.NotifyTo,
	})
	if err := errors.Join(p.errs...); err != nil {
		return nil, err
	}
	return cfg, nil
}

type parser struct {
	getenv func(string) string
	errs   []error
}

func (p *parser) int64(key string, def, minimum int64) int64 {
	s := p.getenv(key)
	if s == "" {
		return def
	}
	v, err := strconv.ParseInt(s, 10, 64)
	if err != nil || v < minimum {
		p.errs = append(p.errs, fmt.Errorf("%s: %q is not an integer >= %d", key, s, minimum))
		return def
	}
	return v
}

func (p *parser) duration(key string, def time.Duration) time.Duration {
	s := p.getenv(key)
	if s == "" {
		return def
	}
	v, err := time.ParseDuration(s)
	if err != nil || v <= 0 {
		p.errs = append(p.errs, fmt.Errorf("%s: %q is not a positive duration, e.g. 1h or 30m", key, s))
		return def
	}
	return v
}

func (p *parser) timeOfDay(key string, def TimeOfDay) TimeOfDay {
	s := p.getenv(key)
	if s == "" {
		return def
	}
	v, err := time.Parse("15:04", s)
	if err != nil {
		p.errs = append(p.errs, fmt.Errorf("%s: %q is not a time of day, e.g. 08:00", key, s))
		return def
	}
	return TimeOfDay{Hour: v.Hour(), Minute: v.Minute()}
}

// allOrNone checks that the variables are all set, or all empty.
func (p *parser) allOrNone(values map[string]string) {
	var set, unset []string
	for _, key := range slices.Sorted(maps.Keys(values)) {
		if values[key] == "" {
			unset = append(unset, key)
		} else {
			set = append(set, key)
		}
	}
	if len(set) > 0 && len(unset) > 0 {
		p.errs = append(p.errs, fmt.Errorf("%s: set also %s, or none of them",
			strings.Join(set, ", "), strings.Join(unset, ", ")))
	}
}

func (p *parser) trustedProxies(key string) proxy.Trusted {
	v, err := proxy.Parse(p.getenv(key))
	if err != nil {
		p.errs = append(p.errs, fmt.Errorf("%s: %w", key, err))
	}
	return v
}
