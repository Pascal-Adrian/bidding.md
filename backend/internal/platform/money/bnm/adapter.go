// Package bnm adapts the National Bank of Moldova's official exchange-rate service to
// money.RateProvider (the Adapter pattern: money.RateProvider is the Target, BNM's XML service
// the Adaptee, Adapter the Adapter).
//
// BNM publishes one official rate per currency per day, as XML:
//
//	<ValCurs Date="08.12.2026" name="Official exchange rate">
//	  <Valute ID="47">
//	    <NumCode>978</NumCode><CharCode>EUR</CharCode><Nominal>1</Nominal>
//	    <Name>Euro</Name><Value>20.1169</Value>
//	  </Valute>
//	  …
//	</ValCurs>
//
// Value is how many lei Nominal units are worth (Nominal is 10 or 100 for small currencies).
// The adapter reads EUR and USD into exact fractions; it never goes through float64.
package bnm

import (
	"context"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"
	_ "time/tzdata" // Europe/Chisinau must load on distroless too

	"github.com/Pascal-Adrian/bidding.md/backend/internal/platform/money"
)

// DefaultURL is BNM's XML endpoint; the adapter adds ?get_xml=1&date=DD.MM.YYYY.
const DefaultURL = "https://www.bnm.md/en/official_exchange_rates"

// dateLayout is BNM's date format, in the query and in ValCurs/@Date.
const dateLayout = "02.01.2006"

// lookBack is how many earlier days the adapter tries when a day has no EUR/USD rates (before
// the day's publication, or a day BNM didn't publish).
const lookBack = 3

// maxBody caps the response: the real document is about 7 KB.
const maxBody = 1 << 20

var (
	// ErrUnavailable: the service could not be reached or answered with an error status.
	ErrUnavailable = errors.New("bnm: exchange-rate service unavailable")
	// ErrBadResponse: the answer isn't the XML document described above.
	ErrBadResponse = errors.New("bnm: unexpected exchange-rate response")
)

// wanted are the currencies the platform needs from the document.
var wanted = []money.Currency{money.EUR, money.USD}

// valCurs and valute are BNM's document, as encoding/xml reads it.
type valCurs struct {
	XMLName xml.Name `xml:"ValCurs"`
	Date    string   `xml:"Date,attr"`
	Valutes []valute `xml:"Valute"`
}

type valute struct {
	CharCode string `xml:"CharCode"`
	Nominal  string `xml:"Nominal"`
	Value    string `xml:"Value"`
}

// chisinau decides which calendar day "today" is for BNM.
var chisinau = func() *time.Location {
	loc, err := time.LoadLocation("Europe/Chisinau")
	if err != nil { // can't happen with time/tzdata embedded
		return time.FixedZone("EET", 2*60*60)
	}
	return loc
}()

// Adapter fetches the official rates from BNM over HTTP.
type Adapter struct {
	baseURL string
	client  *http.Client     // its Timeout bounds every request
	now     func() time.Time // time.Now; tests replace it
}

// NewAdapter reads rates from baseURL (DefaultURL in production, an httptest server in tests)
// with client.
func NewAdapter(baseURL string, client *http.Client) *Adapter {
	return &Adapter{baseURL: baseURL, client: client, now: time.Now}
}

var _ money.RateProvider = (*Adapter)(nil)

// Latest returns today's official rates in Chisinau, or the most recent earlier day's (up to
// lookBack days) when today's are not published yet.
func (a *Adapter) Latest(ctx context.Context) (money.ExchangeRates, error) {
	day := a.now().In(chisinau)
	var lastErr error
	for range lookBack + 1 {
		rates, err := a.ratesFor(ctx, day)
		if err == nil {
			return rates, nil
		}
		if !errors.Is(err, money.ErrNoRate) {
			return money.ExchangeRates{}, err // a failure, not a missing day: don't retry
		}
		lastErr = err
		day = day.AddDate(0, 0, -1)
	}
	return money.ExchangeRates{}, lastErr
}

// ratesFor asks BNM for one day's document and translates it.
func (a *Adapter) ratesFor(ctx context.Context, day time.Time) (money.ExchangeRates, error) {
	u, err := url.Parse(a.baseURL)
	if err != nil {
		return money.ExchangeRates{}, fmt.Errorf("%w: base URL: %w", ErrUnavailable, err)
	}
	q := u.Query()
	q.Set("get_xml", "1")
	q.Set("date", day.Format(dateLayout))
	u.RawQuery = q.Encode()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return money.ExchangeRates{}, fmt.Errorf("%w: %w", ErrUnavailable, err)
	}
	req.Header.Set("Accept", "text/xml, application/xml")
	resp, err := a.client.Do(req)
	if err != nil {
		return money.ExchangeRates{}, fmt.Errorf("%w: %w", ErrUnavailable, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return money.ExchangeRates{}, fmt.Errorf("%w: status %d", ErrUnavailable, resp.StatusCode)
	}

	var doc valCurs
	if err := xml.NewDecoder(io.LimitReader(resp.Body, maxBody)).Decode(&doc); err != nil {
		return money.ExchangeRates{}, fmt.Errorf("%w: %w", ErrBadResponse, err)
	}
	return translate(doc)
}

// translate turns BNM's document into money.ExchangeRates. A missing EUR or USD entry is
// money.ErrNoRate (the day may not be published); a malformed one is ErrBadResponse.
func translate(doc valCurs) (money.ExchangeRates, error) {
	date, err := time.Parse(dateLayout, strings.TrimSpace(doc.Date))
	if err != nil {
		return money.ExchangeRates{}, fmt.Errorf("%w: date %q", ErrBadResponse, doc.Date)
	}
	byCode := make(map[string]valute, len(doc.Valutes))
	for _, v := range doc.Valutes {
		byCode[strings.TrimSpace(v.CharCode)] = v
	}
	rates := money.ExchangeRates{Date: date, MDLPer: map[money.Currency]money.Rate{money.MDL: {Num: 1, Den: 1}}}
	for _, c := range wanted {
		v, ok := byCode[string(c)]
		if !ok {
			return money.ExchangeRates{}, fmt.Errorf("%w %s on %s", money.ErrNoRate, c, doc.Date)
		}
		r, err := parseRate(v.Value, v.Nominal)
		if err != nil {
			return money.ExchangeRates{}, fmt.Errorf("%w: %s: %w", ErrBadResponse, c, err)
		}
		rates.MDLPer[c] = r
	}
	return rates, nil
}

// decimal is BNM's number format: digits, optionally a dot and up to 6 decimals.
var decimal = regexp.MustCompile(`^[0-9]{1,6}(\.[0-9]{1,6})?$`)

// parseRate reads "20.1169" lei per nominal "1" as the exact fraction 201169/10000 lei per unit.
func parseRate(value, nominal string) (money.Rate, error) {
	value, nominal = strings.TrimSpace(value), strings.TrimSpace(nominal)
	if !decimal.MatchString(value) {
		return money.Rate{}, fmt.Errorf("value %q is not a decimal", value)
	}
	n, err := strconv.ParseInt(nominal, 10, 64)
	if err != nil || n <= 0 || n > 1_000_000 {
		return money.Rate{}, fmt.Errorf("nominal %q is not a positive number", nominal)
	}
	whole, frac, _ := strings.Cut(value, ".")
	num, _ := strconv.ParseInt(whole+frac, 10, 64) // ≤ 12 digits, matched above
	if num == 0 {
		return money.Rate{}, fmt.Errorf("value %q is zero", value)
	}
	den := n
	for range len(frac) {
		den *= 10
	}
	return money.Rate{Num: num, Den: den}, nil
}
