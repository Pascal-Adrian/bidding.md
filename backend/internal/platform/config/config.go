// Package config loads application configuration from environment variables.
package config

import (
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/mail"
	"net/netip"
	"net/url"
	"os"
	"strings"
	"time"
)

// Environment names accepted in APP_ENV.
const (
	EnvDevelopment = "development"
	EnvProduction  = "production"
)

// Config holds all runtime settings. It is built once at startup by Load.
type Config struct {
	Env             string        // APP_ENV: "development" or "production"
	HTTPAddr        string        // HTTP_ADDR: listen address, e.g. ":8080"
	DatabaseURL     string        // DATABASE_URL: postgres://user:pass@host:5432/db?sslmode=disable
	LogLevel        slog.Level    // LOG_LEVEL: debug, info, warn, error
	ShutdownTimeout time.Duration // SHUTDOWN_TIMEOUT: e.g. "10s"
	// CORS_ALLOWED_ORIGINS: comma-separated origins allowed to call the API from a browser,
	// e.g. "https://preview.bidding.md,http://localhost:4173". Empty (default): same origin only.
	CORSAllowedOrigins []string
	// TRUSTED_PROXIES: comma-separated CIDRs of the reverse proxies in front of the backend
	// (Caddy's Docker network in production). Only X-Forwarded-For entries added by these
	// proxies are believed. Default: loopback ("127.0.0.1/8,::1/128").
	TrustedProxies []string
	SMTPAddr       string // SMTP_ADDR: host:port of the mail server. Default: Mailpit on localhost:1025
	MailFrom       string // MAIL_FROM: From header of outgoing email, e.g. "bidding.md <no-reply@bidding.md>"
	MediaDir       string // MEDIA_DIR: directory for uploaded photos (local disk storage). Default: ./data/media
	// BNM_URL: BNM's official exchange-rate XML endpoint (without the query). Default: BNM's
	// English endpoint. Tests and offline development can point it at a local server.
	BNMURL   string
	RatesTTL time.Duration // RATES_TTL: how long fetched exchange rates are reused, e.g. "1h". Default: 1h
	// WEB_DIR: the built SPA (web/apps/auto/dist). When set, this binary serves its files and
	// answers every other page URL with its index.html (title and Open Graph tags filled in for
	// auction pages). Empty (default): not served; in development Vite serves the app.
	WebDir string
	// PUBLIC_URL: the site's address as visitors see it, e.g. "https://auto.bidding.md", without a
	// trailing slash. Absolute links need it: og:url, og:image, sitemap.xml, robots.txt.
	// Default in development: http://localhost:8080; required in production.
	PublicURL string
}

// defaultDevPublicURL is PUBLIC_URL when it isn't set in development.
const defaultDevPublicURL = "http://localhost:8080"

// defaultBNMURL is BNM's endpoint; bnm.DefaultURL holds the same value (config doesn't import it).
const defaultBNMURL = "https://www.bnm.md/en/official_exchange_rates"

// defaultTrustedProxies is used when TRUSTED_PROXIES is not set: only a proxy on this machine.
const defaultTrustedProxies = "127.0.0.1/8,::1/128"

// Load reads configuration from the process environment.
func Load() (Config, error) {
	return LoadFrom(os.Getenv)
}

// LoadFrom reads configuration using getenv to look up variables.
// Tests pass a map-backed function instead of touching the real environment.
func LoadFrom(getenv func(string) string) (Config, error) {
	cfg := Config{
		Env:             valueOr(getenv("APP_ENV"), EnvDevelopment),
		HTTPAddr:        valueOr(getenv("HTTP_ADDR"), ":8080"),
		DatabaseURL:     getenv("DATABASE_URL"),
		LogLevel:        slog.LevelInfo,
		ShutdownTimeout: 10 * time.Second,
		SMTPAddr:        valueOr(getenv("SMTP_ADDR"), "localhost:1025"),
		MailFrom:        valueOr(getenv("MAIL_FROM"), "bidding.md <no-reply@bidding.md>"),
		MediaDir:        valueOr(getenv("MEDIA_DIR"), "./data/media"),
		BNMURL:          valueOr(getenv("BNM_URL"), defaultBNMURL),
		RatesTTL:        time.Hour,
		WebDir:          getenv("WEB_DIR"),
		PublicURL:       getenv("PUBLIC_URL"),
	}
	if cfg.PublicURL == "" && cfg.Env == EnvDevelopment {
		cfg.PublicURL = defaultDevPublicURL
	}

	if s := getenv("LOG_LEVEL"); s != "" {
		// slog.Level implements encoding.TextUnmarshaler ("debug", "INFO", "warn+2", ...).
		if err := cfg.LogLevel.UnmarshalText([]byte(s)); err != nil {
			return Config{}, fmt.Errorf("config: LOG_LEVEL: %w", err)
		}
	}

	if s := getenv("SHUTDOWN_TIMEOUT"); s != "" {
		d, err := time.ParseDuration(s)
		if err != nil {
			return Config{}, fmt.Errorf("config: SHUTDOWN_TIMEOUT: %w", err)
		}
		cfg.ShutdownTimeout = d
	}

	if s := getenv("RATES_TTL"); s != "" {
		d, err := time.ParseDuration(s)
		if err != nil {
			return Config{}, fmt.Errorf("config: RATES_TTL: %w", err)
		}
		cfg.RatesTTL = d
	}

	cfg.CORSAllowedOrigins = splitList(getenv("CORS_ALLOWED_ORIGINS"))
	cfg.TrustedProxies = splitList(valueOr(getenv("TRUSTED_PROXIES"), defaultTrustedProxies))

	if err := cfg.Validate(); err != nil {
		return Config{}, fmt.Errorf("config: %w", err)
	}
	return cfg, nil
}

// Validate checks that the loaded values make sense together.
func (c Config) Validate() error {
	var errs []error
	if c.Env != EnvDevelopment && c.Env != EnvProduction {
		errs = append(errs, fmt.Errorf("APP_ENV must be %q or %q, got %q", EnvDevelopment, EnvProduction, c.Env))
	}
	if c.HTTPAddr == "" {
		errs = append(errs, errors.New("HTTP_ADDR must not be empty"))
	}
	if c.DatabaseURL == "" {
		errs = append(errs, errors.New("DATABASE_URL is required"))
	}
	if c.ShutdownTimeout <= 0 {
		errs = append(errs, fmt.Errorf("SHUTDOWN_TIMEOUT must be positive, got %s", c.ShutdownTimeout))
	}
	for _, o := range c.CORSAllowedOrigins {
		if err := validateOrigin(o); err != nil {
			errs = append(errs, fmt.Errorf("CORS_ALLOWED_ORIGINS: %w", err))
		}
	}
	if len(c.TrustedProxies) == 0 {
		errs = append(errs, errors.New("TRUSTED_PROXIES must list at least one CIDR"))
	}
	for _, p := range c.TrustedProxies {
		if _, err := netip.ParsePrefix(p); err != nil {
			errs = append(errs, fmt.Errorf("TRUSTED_PROXIES: %w", err))
		}
	}
	if _, port, err := net.SplitHostPort(c.SMTPAddr); err != nil || port == "" {
		errs = append(errs, fmt.Errorf("SMTP_ADDR must be host:port, got %q", c.SMTPAddr))
	}
	if _, err := mail.ParseAddress(c.MailFrom); err != nil {
		errs = append(errs, fmt.Errorf("MAIL_FROM: %w", err))
	}
	if u, err := url.Parse(c.BNMURL); err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		errs = append(errs, fmt.Errorf("BNM_URL must be an http(s) URL, got %q", c.BNMURL))
	}
	if c.RatesTTL <= 0 {
		errs = append(errs, fmt.Errorf("RATES_TTL must be positive, got %s", c.RatesTTL))
	}
	if c.PublicURL == "" {
		errs = append(errs, errors.New("PUBLIC_URL is required in production"))
	} else if err := validateOrigin(c.PublicURL); err != nil {
		errs = append(errs, fmt.Errorf("PUBLIC_URL: %w", err))
	}
	return errors.Join(errs...)
}

// validateOrigin accepts exactly what a browser sends in the Origin header:
// "http(s)://host[:port]" with nothing after it. "*" is rejected because the API uses cookies.
func validateOrigin(o string) error {
	u, err := url.Parse(o)
	if err != nil {
		return fmt.Errorf("%q: %w", o, err)
	}
	if (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" ||
		u.Path != "" || u.RawQuery != "" || u.Fragment != "" || u.User != nil {
		return fmt.Errorf("%q must look like https://host[:port] (no path, no trailing slash)", o)
	}
	return nil
}

// IsProduction reports whether the app runs in production mode.
func (c Config) IsProduction() bool { return c.Env == EnvProduction }

// splitList splits a comma-separated value, trimming spaces and dropping empty items.
func splitList(s string) []string {
	var out []string
	for item := range strings.SplitSeq(s, ",") {
		if item = strings.TrimSpace(item); item != "" {
			out = append(out, item)
		}
	}
	return out
}

func valueOr(v, fallback string) string {
	if v == "" {
		return fallback
	}
	return v
}
