package config

import (
	"log/slog"
	"testing"
	"time"
)

func TestLoadFrom(t *testing.T) {
	tests := []struct {
		name    string
		env     map[string]string
		want    Config
		wantErr bool
	}{
		{
			name: "defaults",
			env:  map[string]string{},
			want: Config{Env: EnvDevelopment, HTTPAddr: ":8080", LogLevel: slog.LevelInfo, ShutdownTimeout: 10 * time.Second},
		},
		{
			name: "all set",
			env: map[string]string{
				"APP_ENV":          "production",
				"HTTP_ADDR":        "127.0.0.1:9000",
				"LOG_LEVEL":        "debug",
				"SHUTDOWN_TIMEOUT": "3s",
			},
			want: Config{Env: EnvProduction, HTTPAddr: "127.0.0.1:9000", LogLevel: slog.LevelDebug, ShutdownTimeout: 3 * time.Second},
		},
		{name: "unknown env", env: map[string]string{"APP_ENV": "staging"}, wantErr: true},
		{name: "bad log level", env: map[string]string{"LOG_LEVEL": "loud"}, wantErr: true},
		{name: "bad timeout", env: map[string]string{"SHUTDOWN_TIMEOUT": "soon"}, wantErr: true},
		{name: "negative timeout", env: map[string]string{"SHUTDOWN_TIMEOUT": "-1s"}, wantErr: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			getenv := func(key string) string { return tt.env[key] }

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
			if got != tt.want {
				t.Errorf("LoadFrom() = %+v, want %+v", got, tt.want)
			}
		})
	}
}
