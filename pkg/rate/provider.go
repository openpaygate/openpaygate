package rate

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/shopspring/decimal"
	"golang.org/x/sync/singleflight"
)

type cachedRate struct {
	usdPerFiat decimal.Decimal
	fetchedAt  time.Time
}

// Provider fetches fiat -> USD exchange rates with multi-source fallback, singleflight deduplication,
// optional fixed fiat-per-USD overrides, optional markup (bps), and 30m stale cache.
type Provider struct {
	client          *http.Client
	sf              singleflight.Group
	mu              sync.RWMutex
	cache           map[string]cachedRate
	freshTTL        time.Duration
	maxStale        time.Duration
	markupBps       int
	fixedFiatPerUSD map[string]decimal.Decimal
}

func NewProvider() *Provider { return NewProviderWithOptions(0, nil) }

func NewProviderWithOptions(markupBps int, fixedFiatPerUSD map[string]decimal.Decimal) *Provider {
	p := &Provider{
		client:   &http.Client{Timeout: 5 * time.Second},
		cache:    make(map[string]cachedRate),
		freshTTL: 60 * time.Second,
		maxStale: 30 * time.Minute,
	}
	p.UpdateOptions(markupBps, fixedFiatPerUSD)
	return p
}

func (p *Provider) UpdateOptions(markupBps int, fixedFiatPerUSD map[string]decimal.Decimal) {
	overrides := make(map[string]decimal.Decimal, len(fixedFiatPerUSD))
	for k, v := range fixedFiatPerUSD {
		if v.GreaterThan(decimal.Zero) {
			overrides[strings.ToUpper(strings.TrimSpace(k))] = v
		}
	}
	p.mu.Lock()
	p.markupBps = markupBps
	p.fixedFiatPerUSD = overrides
	p.mu.Unlock()
}

func isValidCurrencyCode(code string) bool {
	if len(code) != 3 {
		return false
	}
	for i := 0; i < 3; i++ {
		if code[i] < 'A' || code[i] > 'Z' {
			return false
		}
	}
	return true
}

func (p *Provider) GetUSDPerFiat(ctx context.Context, fiatCurrency string) (decimal.Decimal, error) {
	code := strings.ToUpper(strings.TrimSpace(fiatCurrency))
	if code == "" || code == "USD" || code == "USDT" || code == "USDC" {
		return decimal.NewFromInt(1), nil
	}
	if !isValidCurrencyCode(code) {
		return decimal.Zero, fmt.Errorf("invalid currency code: %q", fiatCurrency)
	}

	p.mu.RLock()
	fixed, hasFixed := p.fixedFiatPerUSD[code]
	cached, ok := p.cache[code]
	markupBps := p.markupBps
	p.mu.RUnlock()

	if hasFixed && fixed.GreaterThan(decimal.Zero) {
		return decimal.NewFromInt(1).DivRound(fixed, 8), nil
	}

	now := time.Now()
	if ok && now.Sub(cached.fetchedAt) <= p.freshTTL {
		return applyMarkupBps(cached.usdPerFiat, markupBps), nil
	}

	// Singleflight prevents thundering herd on upstream rate APIs when cache expires.
	v, err, _ := p.sf.Do(code, func() (any, error) {
		fetchCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
		defer cancel()
		r, fErr := p.fetchMultiSource(fetchCtx, code)
		if fErr != nil {
			return decimal.Zero, fErr
		}
		p.mu.Lock()
		p.cache[code] = cachedRate{usdPerFiat: r, fetchedAt: time.Now()}
		p.mu.Unlock()
		return r, nil
	})
	if err == nil {
		p.mu.RLock()
		markupBps = p.markupBps
		p.mu.RUnlock()
		return applyMarkupBps(v.(decimal.Decimal), markupBps), nil
	}

	if ok && now.Sub(cached.fetchedAt) <= p.maxStale {
		return applyMarkupBps(cached.usdPerFiat, markupBps), nil
	}
	return decimal.Zero, fmt.Errorf("failed to fetch rate for %s: %w", code, err)
}

func applyMarkupBps(rate decimal.Decimal, markupBps int) decimal.Decimal {
	if markupBps == 0 {
		return rate
	}
	factor := decimal.NewFromInt(10000 + int64(markupBps)).Div(decimal.NewFromInt(10000))
	return rate.Mul(factor).Round(8)
}

func (p *Provider) fetchMultiSource(ctx context.Context, code string) (decimal.Decimal, error) {
	esc := url.QueryEscape(code)
	if r, err := p.fetchJSONRate(ctx, "https://api.frankfurter.app/latest?from="+esc+"&to=USD", "frankfurter"); err == nil {
		return r, nil
	}
	return p.fetchJSONRate(ctx, "https://open.er-api.com/v6/latest/"+url.PathEscape(code), "open.er-api")
}

func (p *Provider) fetchJSONRate(ctx context.Context, endpoint, source string) (decimal.Decimal, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return decimal.Zero, err
	}
	resp, err := p.client.Do(req)
	if err != nil {
		return decimal.Zero, err
	}
	defer func() {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 16<<10))
		_ = resp.Body.Close()
	}()
	if resp.StatusCode != http.StatusOK {
		return decimal.Zero, fmt.Errorf("%s status %d", source, resp.StatusCode)
	}
	var body struct {
		Rates map[string]json.Number `json:"rates"`
	}
	dec := json.NewDecoder(io.LimitReader(resp.Body, 256<<10))
	dec.UseNumber()
	if err := dec.Decode(&body); err != nil {
		return decimal.Zero, err
	}
	n, ok := body.Rates["USD"]
	if !ok {
		return decimal.Zero, fmt.Errorf("%s: USD rate missing", source)
	}
	r, err := decimal.NewFromString(n.String())
	if err != nil || r.LessThanOrEqual(decimal.Zero) {
		return decimal.Zero, fmt.Errorf("%s: invalid rate %q", source, n.String())
	}
	return r, nil
}
