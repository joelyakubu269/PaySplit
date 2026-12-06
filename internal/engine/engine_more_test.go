package engine

import (
	"fmt"
	"math/rand"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// 1. No rules is valid: nothing allocated, the whole income is the remainder.
func TestSplit_EmptyRules(t *testing.T) {
	for _, rules := range [][]Rule{nil, {}} {
		res, err := Split(1_000_000, 0, rules)
		require.NoError(t, err)

		// NotNil matters: a nil slice becomes null in JSON, an empty one becomes [].
		assert.NotNil(t, res.Allocations)
		assert.Empty(t, res.Allocations)
		assert.Equal(t, int64(1_000_000), res.RemainderKobo)
	}
}

// 2. Same priority: the order falls back to ID, so it is the same on every run.
func TestSplit_TieBrokenByID(t *testing.T) {
	rules := []Rule{
		{ID: "b", Type: RuleFixed, AmountKobo: 100, Priority: 1},
		{ID: "a", Type: RuleFixed, AmountKobo: 100, Priority: 1},
	}

	res, err := Split(1000, 0, rules)
	require.NoError(t, err)

	require.Len(t, res.Allocations, 2)
	assert.Equal(t, "a", res.Allocations[0].RuleID)
	assert.Equal(t, "b", res.Allocations[1].RuleID)
}

// 3. Rules that use up the income exactly leave nothing behind.
func TestSplit_ExactlyUsesIncome(t *testing.T) {
	rules := []Rule{
		{ID: "a", Type: RuleFixed, AmountKobo: 600, Priority: 1},
		{ID: "b", Type: RuleFixed, AmountKobo: 400, Priority: 2},
	}

	res, err := Split(1000, 0, rules)
	require.NoError(t, err)

	assert.Equal(t, int64(0), res.RemainderKobo)
}

// 4. Priority must be 1 or more.
func TestSplit_RejectsPriorityBelowOne(t *testing.T) {
	for _, p := range []int{0, -1} {
		rules := []Rule{{ID: "a", Type: RuleFixed, AmountKobo: 100, Priority: p}}

		_, err := Split(1000, 0, rules)
		assert.ErrorIs(t, err, ErrInvalidRule, "priority %d", p)
	}
}

// 5. Whatever the input, money is never created or lost.
// The seed is fixed, so any failure can be reproduced exactly.
func TestSplit_InvariantHoldsForRandomInputs(t *testing.T) {
	rng := rand.New(rand.NewSource(42))
	succeeded := 0

	for i := 0; i < 1000; i++ {
		income := rng.Int63n(1_000_000_000_000) + 1 // 1 kobo up to about 10 billion naira
		n := rng.Intn(7)                            // 0 to 6 rules

		// Keep percent rules from totalling over 100%, so only over-allocation
		// (fixed amounts too big) can reject an input.
		maxBP := int64(10000)
		if n > 0 {
			maxBP = 10000 / int64(n)
		}

		rules := make([]Rule, 0, n)
		for j := 0; j < n; j++ {
			r := Rule{ID: fmt.Sprintf("r%d", j), Priority: rng.Intn(5) + 1}
			if rng.Intn(2) == 0 {
				r.Type = RuleFixed
				r.AmountKobo = rng.Int63n(income) + 1
			} else {
				r.Type = RulePercent
				r.BasisPoints = rng.Int63n(maxBP) + 1
			}
			rules = append(rules, r)
		}

		res, err := Split(income, 0, rules)
		if err != nil {
			require.ErrorIs(t, err, ErrOverAllocated, "iteration %d", i)
			continue
		}
		succeeded++

		var total int64
		for _, a := range res.Allocations {
			assert.GreaterOrEqual(t, a.AmountKobo, int64(0), "iteration %d", i)
			total += a.AmountKobo
		}
		assert.Len(t, res.Allocations, len(rules), "iteration %d", i)
		assert.GreaterOrEqual(t, res.RemainderKobo, int64(0), "iteration %d", i)
		assert.Equal(t, income, total+res.RemainderKobo, "iteration %d", i)
	}

	// Guard against a test that passes only because every case was rejected.
	assert.GreaterOrEqual(t, succeeded, 100)
}
