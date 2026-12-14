package order

import (
	"math/rand/v2"

	"github.com/shopspring/decimal"

	"github.com/openpaygate/openpaygate/pkg/domain"
)

const (
	fpScale          int64 = 10_000 // 4 decimal places (0.0001)
	maxAbsSteps      int64 = 5_000  // 0.5000
	minPoolSteps     int64 = 99     // 0.0099
	primaryMaxSteps  int64 = 999    // 0.0999
)

// AllocateFingerprint selects a randomized unused 4-decimal amount above baseAmount
// using fixed-point int64 micro-units (zero heap allocations in the hot probe loop).
func AllocateFingerprint(baseAmount decimal.Decimal, activeAmounts []decimal.Decimal) (decimal.Decimal, error) {
	base := baseAmount.Round(2)
	if base.LessThanOrEqual(decimal.Zero) {
		return decimal.Zero, domain.ErrInvalidInput
	}

	baseUnits := base.Shift(4).IntPart()

	// Compute max allowed steps: min(0.50, max(0.0099, base * 1%))
	maxSteps := baseUnits / 100
	if maxSteps < minPoolSteps {
		maxSteps = minPoolSteps
	}
	if maxSteps > maxAbsSteps {
		maxSteps = maxAbsSteps
	}

	used := make(map[int64]struct{}, len(activeAmounts))
	for _, a := range activeAmounts {
		used[a.Round(4).Shift(4).IntPart()] = struct{}{}
	}

	primaryMax := min(primaryMaxSteps, maxSteps)
	if step, ok := pickUnusedStep(baseUnits, 1, primaryMax, used); ok {
		return decimal.New(baseUnits+step, -4), nil
	}
	if maxSteps > primaryMax {
		if step, ok := pickUnusedStep(baseUnits, primaryMax+1, maxSteps, used); ok {
			return decimal.New(baseUnits+step, -4), nil
		}
	}
	return decimal.Zero, domain.ErrFingerprintExhausted
}

func pickUnusedStep(baseUnits, minStep, maxStep int64, used map[int64]struct{}) (int64, bool) {
	span := maxStep - minStep + 1
	if span <= 0 {
		return 0, false
	}
	// Fast path: 32 zero-allocation random probes.
	for i := 0; i < 32; i++ {
		step := minStep + rand.Int64N(span)
		if _, exists := used[baseUnits+step]; !exists {
			return step, true
		}
	}
	// Dense fallback: randomized linear sweep.
	start := rand.Int64N(span)
	for i := int64(0); i < span; i++ {
		step := minStep + ((start + i) % span)
		if _, exists := used[baseUnits+step]; !exists {
			return step, true
		}
	}
	return 0, false
}
