// Package engine computes how an income is divided across a user's split rules.
//
// It is pure: no database, network or HTTP. Money is int64 kobo and percentages
// are basis points, so there is no floating-point arithmetic anywhere.
package engine

import (
	"fmt"
	"math"
	"sort"
)

// Split allocates income across rules and returns one Allocation per rule plus
// the remainder nobody claimed. Percent rules are taken from the full income.
//
// expected is the user's expected salary in kobo; a smaller income is rejected
// with ErrBelowExpected. Pass 0 to skip that check. Callers must still credit a
// rejected deposit to the collection wallet so received money is never lost.
//
// An empty rules slice is valid: the whole income is the remainder.
func Split(income, expected int64, rules []Rule) (Result, error) {
	if income <= 0 {
		return Result{}, ErrInvalidIncome
	}
	if income < expected {
		return Result{}, fmt.Errorf("%w: got %d, need %d", ErrBelowExpected, income, expected)
	}

	// Validate here rather than trusting the caller: this function moves money,
	// and rules may come from stored rows that predate a validation change.
	seen := make(map[string]bool, len(rules))
	var percentTotal int64
	for _, r := range rules {
		if err := Validate(r); err != nil {
			return Result{}, err
		}
		if seen[r.ID] {
			return Result{}, fmt.Errorf("%w: duplicate id %q", ErrInvalidRule, r.ID)
		}
		seen[r.ID] = true
		if r.Type == RulePercent {
			percentTotal += r.BasisPoints
		}
	}
	if percentTotal > 10000 {
		return Result{}, ErrPercentOver100
	}

	allocations := make([]Allocation, 0, len(rules)) // non-nil so JSON encodes []
	remaining := income

	for _, r := range sortByPriority(rules) {
		amount, err := allocationFor(income, r)
		if err != nil {
			return Result{}, err
		}
		// Compare against what is left instead of summing: total+amount could
		// overflow int64 and wrap negative, slipping past the check.
		if amount > remaining {
			return Result{}, ErrOverAllocated
		}
		remaining -= amount
		allocations = append(allocations, Allocation{RuleID: r.ID, AmountKobo: amount})
	}

	// Safety net: recompute the total independently so a future edit to the loop
	// can never produce a result that creates or loses money.
	check := remaining
	for _, a := range allocations {
		check += a.AmountKobo
	}
	if check != income {
		return Result{}, ErrInvariant
	}

	return Result{Allocations: allocations, RemainderKobo: remaining}, nil
}

// Validate checks a single rule. Checks that span rules (duplicate IDs, percent
// total) are in Split; checks that need the database belong to the service.
//
// It also guarantees BasisPoints is at least 1 for percent rules, which
// allocationFor relies on to avoid dividing by zero.
func Validate(r Rule) error {
	if r.ID == "" {
		return fmt.Errorf("%w: empty id", ErrInvalidRule)
	}

	switch r.Type {
	case RuleFixed:
		if r.AmountKobo <= 0 {
			return fmt.Errorf("%w: rule %q is fixed but has no positive amount", ErrInvalidRule, r.ID)
		}
		// Reject the unused field so a value is never silently ignored.
		if r.BasisPoints != 0 {
			return fmt.Errorf("%w: rule %q is fixed but has basis points", ErrInvalidRule, r.ID)
		}
	case RulePercent:
		if r.BasisPoints < 1 || r.BasisPoints > 10000 {
			return fmt.Errorf("%w: rule %q needs basis points from 1 to 10000", ErrInvalidRule, r.ID)
		}
		if r.AmountKobo != 0 {
			return fmt.Errorf("%w: rule %q is percent but has an amount", ErrInvalidRule, r.ID)
		}
	default:
		return fmt.Errorf("%w: rule %q has unknown type %q", ErrInvalidRule, r.ID, r.Type)
	}

	if r.Priority < 1 {
		return fmt.Errorf("%w: rule %q needs a priority of 1 or more", ErrInvalidRule, r.ID)
	}
	return nil
}

// sortByPriority returns a copy of rules ordered by priority, lowest first.
// Ties are broken by ID so the order is identical on every run.
func sortByPriority(rules []Rule) []Rule {
	// sort.Slice reorders in place, so sort a copy to leave the caller's slice alone.
	sorted := make([]Rule, len(rules))
	copy(sorted, rules)

	sort.Slice(sorted, func(i, j int) bool {
		if sorted[i].Priority != sorted[j].Priority {
			return sorted[i].Priority < sorted[j].Priority
		}
		return sorted[i].ID < sorted[j].ID
	})
	return sorted
}

// allocationFor returns the kobo a single rule receives from income.
func allocationFor(income int64, r Rule) (int64, error) {
	switch r.Type {
	case RuleFixed:
		return r.AmountKobo, nil

	case RulePercent:
		// Check before multiplying: an overflowing product wraps silently.
		// Validate guarantees BasisPoints >= 1, so the division is safe.
		if income > math.MaxInt64/r.BasisPoints {
			return 0, ErrOverflow
		}
		// Multiply before dividing to keep precision. Integer division rounds
		// down; the dropped fraction of a kobo ends up in the remainder.
		return income * r.BasisPoints / 10000, nil
	}
	return 0, fmt.Errorf("%w: unknown type %q", ErrInvalidRule, r.Type)
}
