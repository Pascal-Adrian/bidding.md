package bnm

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/Pascal-Adrian/bidding.md/backend/internal/platform/money"
)

// document is BNM's answer in the shape it really has (trimmed to a few currencies, values of
// 08.12.2026). JPY shows a Nominal other than 1.
func document(date string) string {
	return fmt.Sprintf(`<?xml version="1.0" encoding="UTF-8"?>
<ValCurs Date="%s" name="Official exchange rate">
  <Valute ID="47"><NumCode>978</NumCode><CharCode>EUR</CharCode><Nominal>1</Nominal><Name>Euro</Name><Value>20.1169</Value></Valute>
  <Valute ID="44"><NumCode>840</NumCode><CharCode>USD</CharCode><Nominal>1</Nominal><Name>US Dollar</Name><Value>18.5060</Value></Valute>
  <Valute ID="36"><NumCode>392</NumCode><CharCode>JPY</CharCode><Nominal>100</Nominal><Name>Japanese Yen</Name><Value>12.0456</Value></Valute>
</ValCurs>`, date)
}

// server answers each date with the body in pages (missing dates: an empty ValCurs) and
// records the dates asked for.
func server(t *testing.T, pages map[string]string) (*httptest.Server, *[]string) {
	t.Helper()
	var asked []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("get_xml") != "1" {
			http.Error(w, "no get_xml", http.StatusBadRequest)
			return
		}
		date := r.URL.Query().Get("date")
		asked = append(asked, date)
		body, ok := pages[date]
		if !ok {
			body = fmt.Sprintf(`<?xml version="1.0" encoding="UTF-8"?><ValCurs Date="%s" name="Official exchange rate"></ValCurs>`, date)
		}
		w.Header().Set("Content-Type", "text/xml")
		fmt.Fprint(w, body)
	}))
	t.Cleanup(srv.Close)
	return srv, &asked
}

// adapterAt returns an adapter whose "now" is the given Chisinau time.
func adapterAt(url string, now time.Time) *Adapter {
	a := NewAdapter(url, &http.Client{Timeout: time.Second})
	a.now = func() time.Time { return now }
	return a
}

func TestLatest(t *testing.T) {
	srv, asked := server(t, map[string]string{"09.12.2026": document("09.12.2026")})
	// 00:30 in Chisinau on the 9th is still the 8th in UTC: the day must be Chisinau's.
	now := time.Date(2026, 12, 9, 0, 30, 0, 0, chisinau)
	got, err := adapterAt(srv.URL, now).Latest(context.Background())
	if err != nil {
		t.Fatalf("Latest: %v", err)
	}
	want := money.ExchangeRates{Date: time.Date(2026, 12, 9, 0, 0, 0, 0, time.UTC), MDLPer: map[money.Currency]money.Rate{
		money.MDL: {Num: 1, Den: 1}, money.EUR: {Num: 201169, Den: 10000}, money.USD: {Num: 185060, Den: 10000}}}
	if !got.Date.Equal(want.Date) || len(got.MDLPer) != 3 {
		t.Fatalf("Latest = %+v, want %+v", got, want)
	}
	for c, r := range want.MDLPer {
		if got.MDLPer[c] != r {
			t.Errorf("MDLPer[%s] = %v, want %v", c, got.MDLPer[c], r)
		}
	}
	if len(*asked) != 1 || (*asked)[0] != "09.12.2026" {
		t.Errorf("asked for %v", *asked)
	}
}

// TestLatestFallsBack: before today's rates are published (or on a day without rates) the
// adapter takes the most recent earlier day, at most lookBack days back.
func TestLatestFallsBack(t *testing.T) {
	srv, asked := server(t, map[string]string{"07.12.2026": document("07.12.2026")})
	got, err := adapterAt(srv.URL, time.Date(2026, 12, 9, 8, 0, 0, 0, chisinau)).Latest(context.Background())
	if err != nil {
		t.Fatalf("Latest: %v", err)
	}
	if got.Date.Day() != 7 || len(*asked) != 3 {
		t.Errorf("date %v after asking %v; want the 7th after 3 requests", got.Date, *asked)
	}

	srv, asked = server(t, map[string]string{})
	_, err = adapterAt(srv.URL, time.Date(2026, 12, 9, 8, 0, 0, 0, chisinau)).Latest(context.Background())
	if !errors.Is(err, money.ErrNoRate) || len(*asked) != lookBack+1 {
		t.Errorf("no rates at all: %v after %d requests; want ErrNoRate after %d", err, len(*asked), lookBack+1)
	}
}

func TestLatestFailures(t *testing.T) {
	now := time.Date(2026, 12, 9, 12, 0, 0, 0, chisinau)
	bad := func(body string) map[string]string { return map[string]string{"09.12.2026": body} }
	tests := []struct {
		name  string
		pages map[string]string
		want  error
	}{
		{"not XML", bad("<html>maintenance</html>"), ErrBadResponse},
		{"bad date", bad(`<ValCurs Date="2026-12-09"><Valute><CharCode>EUR</CharCode><Nominal>1</Nominal><Value>20.1</Value></Valute></ValCurs>`), ErrBadResponse},
		{"comma decimal", bad(`<ValCurs Date="09.12.2026">
			<Valute><CharCode>EUR</CharCode><Nominal>1</Nominal><Value>20,1169</Value></Valute>
			<Valute><CharCode>USD</CharCode><Nominal>1</Nominal><Value>18.5060</Value></Valute></ValCurs>`), ErrBadResponse},
		{"zero nominal", bad(`<ValCurs Date="09.12.2026">
			<Valute><CharCode>EUR</CharCode><Nominal>0</Nominal><Value>20.1169</Value></Valute>
			<Valute><CharCode>USD</CharCode><Nominal>1</Nominal><Value>18.5060</Value></Valute></ValCurs>`), ErrBadResponse},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			srv, asked := server(t, tt.pages)
			_, err := adapterAt(srv.URL, now).Latest(context.Background())
			if !errors.Is(err, tt.want) {
				t.Errorf("error = %v, want %v", err, tt.want)
			}
			if len(*asked) != 1 {
				t.Errorf("a malformed answer was retried: %v", *asked)
			}
		})
	}
}

func TestLatestUnavailable(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "down", http.StatusBadGateway)
	}))
	defer srv.Close()
	if _, err := adapterAt(srv.URL, time.Now()).Latest(context.Background()); !errors.Is(err, ErrUnavailable) {
		t.Errorf("502: %v, want ErrUnavailable", err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := adapterAt(srv.URL, time.Now()).Latest(ctx); !errors.Is(err, ErrUnavailable) || !errors.Is(err, context.Canceled) {
		t.Errorf("cancelled: %v, want ErrUnavailable wrapping context.Canceled", err)
	}
}

func TestParseRate(t *testing.T) {
	tests := []struct {
		value, nominal string
		want           money.Rate
		ok             bool
	}{
		{"20.1169", "1", money.Rate{Num: 201169, Den: 10000}, true},
		{"12.0456", "100", money.Rate{Num: 120456, Den: 1000000}, true}, // per 100 yen
		{" 18.5 ", " 1 ", money.Rate{Num: 185, Den: 10}, true},
		{"20", "1", money.Rate{Num: 20, Den: 1}, true},
		{"20,1169", "1", money.Rate{}, false},
		{"-20.1", "1", money.Rate{}, false},
		{"0.0000", "1", money.Rate{}, false},
		{"20.1", "0", money.Rate{}, false},
		{"20.1", "ten", money.Rate{}, false},
		{"2e1", "1", money.Rate{}, false},
		{"", "1", money.Rate{}, false},
	}
	for _, tt := range tests {
		got, err := parseRate(tt.value, tt.nominal)
		if tt.ok != (err == nil) || got != tt.want {
			t.Errorf("parseRate(%q, %q) = %v, %v; want %v ok=%v", tt.value, tt.nominal, got, err, tt.want, tt.ok)
		}
	}
}

// TestBehindCache: the adapter and the proxy together, as cmd/api wires them. Repeated calls
// reach BNM once.
func TestBehindCache(t *testing.T) {
	srv, asked := server(t, map[string]string{"09.12.2026": document("09.12.2026")})
	rates := money.NewCachedRates(adapterAt(srv.URL, time.Date(2026, 12, 9, 15, 0, 0, 0, chisinau)), time.Hour)
	conv := money.NewConverter(rates)
	for range 5 {
		d, err := conv.Display(context.Background(), money.Money{Amount: 1_460_000, Currency: money.EUR})
		if err != nil || d.MDLApprox.Amount != 29_370_000 {
			t.Fatalf("Display = %+v, %v", d, err)
		}
	}
	if len(*asked) != 1 {
		t.Errorf("BNM asked %d times, want 1", len(*asked))
	}
}
