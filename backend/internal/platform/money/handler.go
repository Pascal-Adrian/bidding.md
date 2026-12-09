package money

import (
	"log/slog"
	"math/big"
	"net/http"

	"github.com/Pascal-Adrian/bidding.md/backend/internal/platform/httpx"
)

// ratesResponse is the body of GET /api/rates. Rates are decimal strings (lei per one unit,
// 4 decimals as BNM publishes them), not JSON numbers, so nothing is lost on the way; the web
// app converts with them and formats with Intl.NumberFormat.
type ratesResponse struct {
	Date   string              `json:"date"`   // "2026-12-08": the day the official rates are for
	Source string              `json:"source"` // "BNM"
	MDLPer map[Currency]string `json:"mdlPer"` // {"EUR": "20.1169", "USD": "18.5060", "MDL": "1.0000"}
	// MDLRoundTo is what the approximate lei amount is rounded to, in lei (100), so the web app
	// rounds the way Display does.
	MDLRoundTo int64 `json:"mdlRoundTo"`
}

// ratesCacheMaxAge lets browsers and Caddy reuse the answer for a few minutes; the rates
// change once a day.
const ratesCacheMaxAge = "public, max-age=300"

// RatesHandler serves GET /api/rates: the current official rates for the web app (public).
// It answers 503 when no rates are available (the provider failed and nothing usable is
// cached).
func RatesHandler(rates RateProvider, logger *slog.Logger) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		ex, err := rates.Latest(r.Context())
		if err != nil {
			logger.WarnContext(r.Context(), "exchange rates unavailable", "err", err)
			httpx.WriteError(w, http.StatusServiceUnavailable, httpx.Error{
				Code: "rates_unavailable", Message: "exchange rates are temporarily unavailable"})
			return
		}
		resp := ratesResponse{Date: ex.Date.Format("2006-01-02"), Source: "BNM",
			MDLPer: map[Currency]string{}, MDLRoundTo: mdlRound / minorPerMajor}
		for _, c := range []Currency{EUR, USD, MDL} {
			rt, err := ex.rate(c)
			if err != nil {
				logger.ErrorContext(r.Context(), "exchange rates incomplete", "err", err)
				httpx.WriteError(w, http.StatusServiceUnavailable, httpx.Error{
					Code: "rates_unavailable", Message: "exchange rates are temporarily unavailable"})
				return
			}
			resp.MDLPer[c] = big.NewRat(rt.Num, rt.Den).FloatString(4)
		}
		w.Header().Set("Cache-Control", ratesCacheMaxAge)
		httpx.WriteJSON(w, http.StatusOK, resp)
	}
}
