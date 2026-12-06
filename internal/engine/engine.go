package engine

import (
	"fmt"
	"math"
)

func allocationFor(income int64, r Rule) (int64, error) {
	switch r.Type {
	case RuleFixed:
		return r.AmountKobo, nil
	case RulePercent:
		// guard against income * BasisPoints overflowing int64
		if income > math.MaxInt64/r.BasisPoints {
			return 0, ErrOverflow
		}
		return income * r.BasisPoints / 10000, nil // integer division truncates
	}
	return 0, fmt.Errorf("%w: unknown type %q", ErrInvalidRule, r.Type)
}
