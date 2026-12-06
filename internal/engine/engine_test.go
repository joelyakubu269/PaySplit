package engine

import (
	"math"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// Tola's example from the brief: 600,000 naira (60,000,000 kobo).
func TestSplit_TolaExample(t *testing.T) {
	rules := []Rule{
		{ID: "mum", Type: RuleFixed, AmountKobo: 10_000_000, Priority: 1},
		{ID: "brother", Type: RuleFixed, AmountKobo: 5_000_000, Priority: 2},
		{ID: "savings", Type: RuleFixed, AmountKobo: 20_000_000, Priority: 3},
		{ID: "other", Type: RulePercent, BasisPoints: 1000, Priority: 4},
	}

	res, err := Split(60_000_000, 0, rules)
	require.NoError(t, err)

	assert.Equal(t, []Allocation{
		{RuleID: "mum", AmountKobo: 10_000_000},
		{RuleID: "brother", AmountKobo: 5_000_000},
		{RuleID: "savings", AmountKobo: 20_000_000},
		{RuleID: "other", AmountKobo: 6_000_000},
	}, res.Allocations)
	assert.Equal(t, int64(19_000_000), res.RemainderKobo)
}

// Rules passed in as priorities 2, 1, 3 must come out as 1, 2, 3,
// and the caller's slice must not be reordered.
func TestSplit_OrdersByPriorityWithoutChangingInput(t *testing.T) {
	rules := []Rule{
		{ID: "b", Type: RuleFixed, AmountKobo: 100, Priority: 2},
		{ID: "a", Type: RuleFixed, AmountKobo: 100, Priority: 1},
		{ID: "c", Type: RuleFixed, AmountKobo: 100, Priority: 3},
	}

	res, err := Split(1000, 0, rules)
	require.NoError(t, err)

	require.Len(t, res.Allocations, 3)
	assert.Equal(t, "a", res.Allocations[0].RuleID)
	assert.Equal(t, "b", res.Allocations[1].RuleID)
	assert.Equal(t, "c", res.Allocations[2].RuleID)

	// the original slice is untouched
	assert.Equal(t, "b", rules[0].ID)
	assert.Equal(t, "a", rules[1].ID)
	assert.Equal(t, "c", rules[2].ID)
}

// 1 kobo at 33.33% rounds down to 0, and that kobo stays in the remainder.
func TestSplit_RoundingGoesToRemainder(t *testing.T) {
	rules := []Rule{{ID: "x", Type: RulePercent, BasisPoints: 3333, Priority: 1}}

	res, err := Split(1, 0, rules)
	require.NoError(t, err)

	assert.Equal(t, int64(0), res.Allocations[0].AmountKobo)
	assert.Equal(t, int64(1), res.RemainderKobo)
}

// Cases that must be rejected.
func TestSplit_Errors(t *testing.T) {
	tests := []struct {
		name     string
		income   int64
		expected int64
		rules    []Rule
		wantErr  error
	}{
		{"zero income", 0, 0, nil, ErrInvalidIncome},
		{"below expected", 100, 200, nil, ErrBelowExpected},
		{"over allocated", 1000, 0,
			[]Rule{{ID: "a", Type: RuleFixed, AmountKobo: 2000, Priority: 1}},
			ErrOverAllocated},
		{"percent over 100", 1000, 0,
			[]Rule{
				{ID: "a", Type: RulePercent, BasisPoints: 6000, Priority: 1},
				{ID: "b", Type: RulePercent, BasisPoints: 5000, Priority: 2},
			},
			ErrPercentOver100},
		{"duplicate id", 1000, 0,
			[]Rule{
				{ID: "a", Type: RuleFixed, AmountKobo: 100, Priority: 1},
				{ID: "a", Type: RuleFixed, AmountKobo: 100, Priority: 2},
			},
			ErrInvalidRule},
		{"fixed rule with basis points", 1000, 0,
			[]Rule{{ID: "a", Type: RuleFixed, AmountKobo: 100, BasisPoints: 500, Priority: 1}},
			ErrInvalidRule},
		{"overflow", math.MaxInt64, 0,
			[]Rule{{ID: "a", Type: RulePercent, BasisPoints: 5000, Priority: 1}},
			ErrOverflow},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			_, err := Split(tc.income, tc.expected, tc.rules)
			assert.ErrorIs(t, err, tc.wantErr)
		})
	}
}
