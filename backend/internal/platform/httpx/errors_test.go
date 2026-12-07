package httpx

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestDecodeJSON(t *testing.T) {
	type body struct {
		Name string `json:"name"`
	}
	tests := []struct {
		name    string
		in      string
		wantErr bool
	}{
		{name: "one object", in: `{"name":"ana"}`},
		{name: "unknown field", in: `{"name":"ana","admin":true}`, wantErr: true},
		{name: "two objects", in: `{"name":"a"}{"name":"b"}`, wantErr: true},
		{name: "not JSON", in: `name=ana`, wantErr: true},
		{name: "empty", in: ``, wantErr: true},
		{name: "over 1 MiB", in: `{"name":"` + strings.Repeat("a", maxBodyBytes) + `"}`, wantErr: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var b body
			req := httptest.NewRequest(http.MethodPost, "/", strings.NewReader(tt.in))
			err := DecodeJSON(httptest.NewRecorder(), req, &b)
			if (err != nil) != tt.wantErr {
				t.Errorf("DecodeJSON() error = %v, wantErr %v", err, tt.wantErr)
			}
		})
	}
}
