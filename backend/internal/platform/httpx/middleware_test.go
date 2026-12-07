package httpx

import (
	"bytes"
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"
)

// TestRequestLoggerStatus checks the status the request log records, including
// requests where the handler wrote nothing.
func TestRequestLoggerStatus(t *testing.T) {
	tests := []struct {
		name             string
		handler          http.HandlerFunc
		clientGone       bool
		wantStatus       int
		wantClientClosed bool
	}{
		{
			name:       "status written",
			handler:    func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusTeapot) },
			wantStatus: http.StatusTeapot,
		},
		{
			name:       "nothing written: net/http sends 200",
			handler:    func(w http.ResponseWriter, r *http.Request) {},
			wantStatus: http.StatusOK,
		},
		{
			name:             "nothing written, client gone: not logged as 200",
			handler:          func(w http.ResponseWriter, r *http.Request) {},
			clientGone:       true,
			wantStatus:       0,
			wantClientClosed: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var buf bytes.Buffer
			logger := slog.New(slog.NewJSONHandler(&buf, nil))

			req := httptest.NewRequest(http.MethodGet, "/x", nil)
			if tt.clientGone {
				ctx, cancel := context.WithCancel(req.Context())
				cancel()
				req = req.WithContext(ctx)
			}
			RequestLogger(logger)(tt.handler).ServeHTTP(httptest.NewRecorder(), req)

			var line struct {
				Status       int  `json:"status"`
				ClientClosed bool `json:"client_closed"`
			}
			if err := json.Unmarshal(buf.Bytes(), &line); err != nil {
				t.Fatalf("decode log line %q: %v", buf.String(), err)
			}
			if line.Status != tt.wantStatus {
				t.Errorf("status = %d, want %d", line.Status, tt.wantStatus)
			}
			if line.ClientClosed != tt.wantClientClosed {
				t.Errorf("client_closed = %v, want %v", line.ClientClosed, tt.wantClientClosed)
			}
		})
	}
}
