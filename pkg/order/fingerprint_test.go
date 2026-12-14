package order

import (
	"testing"

	"github.com/shopspring/decimal"
)

func TestAllocateFingerprint(t *testing.T) {
	base := decimal.RequireFromString("19.90")
	var used []decimal.Decimal

	seen := make(map[string]struct{})
	for i := 0; i < 200; i++ {
		amt, err := AllocateFingerprint(base, used)
		if err != nil {
			t.Fatalf("allocation %d failed: %v", i, err)
		}
		key := amt.StringFixed(4)
		if _, dup := seen[key]; dup {
			t.Fatalf("duplicate fingerprint allocated: %s", key)
		}
		if !amt.GreaterThan(base) {
			t.Fatalf("expected fingerprint > base, got %s", key)
		}
		seen[key] = struct{}{}
		used = append(used, amt)
	}
}

func BenchmarkAllocateFingerprint(b *testing.B) {
	base := decimal.RequireFromString("19.90")
	used := make([]decimal.Decimal, 0, 50)
	for i := 1; i <= 50; i++ {
		used = append(used, base.Add(decimal.New(int64(i), -4)))
	}
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, err := AllocateFingerprint(base, used); err != nil {
			b.Fatal(err)
		}
	}
}
