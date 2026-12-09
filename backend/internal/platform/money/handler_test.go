package money

import (
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestRatesHandler(t *testing.T) {
	discard := slog.New(slog.NewTextHandler(io.Discard, nil))

	rec := httptest.NewRecorder()
	RatesHandler(&stubProvider{rates: bnmRates()}, discard)(rec, httptest.NewRequest(http.MethodGet, "/api/rates", nil))
	if rec.Code != http.StatusOK || rec.Header().Get("Cache-Control") == "" {
		t.Fatalf("status %d, Cache-Control %q", rec.Code, rec.Header().Get("Cache-Control"))
	}
	var got ratesResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	want := ratesResponse{Date: "2026-12-08", Source: "BNM", MDLRoundTo: 100,
		MDLPer: map[Currency]string{EUR: "20.1169", USD: "18.5060", MDL: "1.0000"}}
	if got.Date != want.Date || got.Source != want.Source || got.MDLRoundTo != want.MDLRoundTo || len(got.MDLPer) != 3 {
		t.Errorf("body = %+v, want %+v", got, want)
	}
	for c, v := range want.MDLPer {
		if got.MDLPer[c] != v {
			t.Errorf("mdlPer[%s] = %q, want %q", c, got.MDLPer[c], v)
		}
	}

	rec = httptest.NewRecorder()
	RatesHandler(&stubProvider{err: errors.New("bnm down")}, discard)(rec, httptest.NewRequest(http.MethodGet, "/api/rates", nil))
	if rec.Code != http.StatusServiceUnavailable {
		t.Errorf("failing provider: status %d, want 503", rec.Code)
	}
}
