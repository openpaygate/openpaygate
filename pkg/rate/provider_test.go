package rate

import (
	"context"
	"testing"
	"time"

	"github.com/shopspring/decimal"
)

func TestFixedOverrideAndMarkup(t *testing.T) {
	fixed := map[string]decimal.Decimal{
		"CNY": decimal.RequireFromString("7.25"),
	}
	p := NewProviderWithOptions(200, fixed) // +2% markup on live FX, fixed 7.25 CNY/USD

	// Fixed override returns exact 1/7.25 USD per CNY
	r, err := p.GetUSDPerFiat(context.Background(), "cny")
	if err != nil {
		t.Fatalf("fixed override failed: %v", err)
	}
	want := decimal.NewFromInt(1).DivRound(decimal.RequireFromString("7.25"), 8)
	if !r.Equal(want) {
		t.Fatalf("got %s, want %s", r, want)
	}

	// Cached live FX rate applies +2% markup (200 bps)
	p.cache["EUR"] = cachedRate{
		usdPerFiat: decimal.RequireFromString("1.10"),
		fetchedAt:  time.Now(),
	}
	eurRate, err := p.GetUSDPerFiat(context.Background(), "EUR")
	if err != nil {
		t.Fatalf("cached EUR failed: %v", err)
	}
	if !eurRate.Equal(decimal.RequireFromString("1.122")) {
		t.Fatalf("expected 1.122 with +2%% markup, got %s", eurRate)
	}
}
