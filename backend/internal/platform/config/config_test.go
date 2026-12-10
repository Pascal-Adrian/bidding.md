package config

import (
	"log/slog"
	"reflect"
	"testing"
	"time"
)

const testDBURL = "postgres://u:p@localhost:5432/db?sslmode=disable"

func TestLoadFrom(t *testing.T) {
	tests := []struct {
		name    string
		env     map[string]string
		noDB    bool // leave DATABASE_URL unset
		want    Config
		wantErr bool
	}{
		{
			name: "defaults",
			env:  map[string]string{},
			want: Config{Env: EnvDevelopment, HTTPAddr: ":8080", DatabaseURL: testDBURL, LogLevel: slog.LevelInfo, ShutdownTimeout: 10 * time.Second,
				TrustedProxies: []string{"127.0.0.1/8", "::1/128"}, SMTPAddr: "localhost:1025", MailFrom: "bidding.md <no-reply@bidding.md>",
				MediaDir: "./data/media", BNMURL: "https://www.bnm.md/en/official_exchange_rates", RatesTTL: time.Hour,
				PublicURL: "http://localhost:8080"},
		},
		{
			name: "all set",
			env: map[string]string{
				"APP_ENV":              "production",
				"HTTP_ADDR":            "127.0.0.1:9000",
				"LOG_LEVEL":            "debug",
				"SHUTDOWN_TIMEOUT":     "3s",
				"CORS_ALLOWED_ORIGINS": " https://preview.bidding.md, http://localhost:4173 ,",
				"TRUSTED_PROXIES":      "172.18.0.0/16",
				"SMTP_ADDR":            "mailpit:1025",
				"MAIL_FROM":            "no-reply@auto.bidding.md",
				"MEDIA_DIR":            "/data/media",
				"BNM_URL":              "http://localhost:9999/rates",
				"RATES_TTL":            "15m",
				"WEB_DIR":              "/srv/web",
				"PUBLIC_URL":           "https://auto.bidding.md",
			},
			want: Config{
				Env: EnvProduction, HTTPAddr: "127.0.0.1:9000", DatabaseURL: testDBURL, LogLevel: slog.LevelDebug, ShutdownTimeout: 3 * time.Second,
				CORSAllowedOrigins: []string{"https://preview.bidding.md", "http://localhost:4173"},
				TrustedProxies:     []string{"172.18.0.0/16"},
				SMTPAddr:           "mailpit:1025",
				MailFrom:           "no-reply@auto.bidding.md",
				MediaDir:           "/data/media",
				BNMURL:             "http://localhost:9999/rates",
				RatesTTL:           15 * time.Minute,
				WebDir:             "/srv/web",
				PublicURL:          "https://auto.bidding.md",
			},
		},
		{name: "missing DATABASE_URL", env: map[string]string{}, noDB: true, wantErr: true},
		{name: "unknown env", env: map[string]string{"APP_ENV": "staging"}, wantErr: true},
		{name: "bad log level", env: map[string]string{"LOG_LEVEL": "loud"}, wantErr: true},
		{name: "bad timeout", env: map[string]string{"SHUTDOWN_TIMEOUT": "soon"}, wantErr: true},
		{name: "negative timeout", env: map[string]string{"SHUTDOWN_TIMEOUT": "-1s"}, wantErr: true},
		{name: "CORS wildcard", env: map[string]string{"CORS_ALLOWED_ORIGINS": "*"}, wantErr: true},
		{name: "CORS origin with path", env: map[string]string{"CORS_ALLOWED_ORIGINS": "https://bidding.md/"}, wantErr: true},
		{name: "trusted proxy not a CIDR", env: map[string]string{"TRUSTED_PROXIES": "caddy"}, wantErr: true},
		{name: "trusted proxy bare IP", env: map[string]string{"TRUSTED_PROXIES": "10.0.0.1"}, wantErr: true},
		{name: "SMTP address without port", env: map[string]string{"SMTP_ADDR": "mailpit"}, wantErr: true},
		{name: "MAIL_FROM not an address", env: map[string]string{"MAIL_FROM": "bidding.md"}, wantErr: true},
		{name: "BNM_URL not a URL", env: map[string]string{"BNM_URL": "bnm.md/rates"}, wantErr: true},
		{name: "bad RATES_TTL", env: map[string]string{"RATES_TTL": "daily"}, wantErr: true},
		{name: "zero RATES_TTL", env: map[string]string{"RATES_TTL": "0s"}, wantErr: true},
		{name: "production without PUBLIC_URL", env: map[string]string{"APP_ENV": "production"}, wantErr: true},
		{name: "PUBLIC_URL with trailing slash", env: map[string]string{"PUBLIC_URL": "https://auto.bidding.md/"}, wantErr: true},
		{name: "CORS origin without scheme", env: map[string]string{"CORS_ALLOWED_ORIGINS": "bidding.md"}, wantErr: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			getenv := func(key string) string {
				if key == "DATABASE_URL" && !tt.noDB {
					return testDBURL
				}
				return tt.env[key]
			}

			got, err := LoadFrom(getenv)
			if tt.wantErr {
				if err == nil {
					t.Fatalf("LoadFrom() error = nil, want error (got %+v)", got)
				}
				return
			}
			if err != nil {
				t.Fatalf("LoadFrom() unexpected error: %v", err)
			}
			if !reflect.DeepEqual(got, tt.want) {
				t.Errorf("LoadFrom() = %+v, want %+v", got, tt.want)
			}
		})
	}
}
