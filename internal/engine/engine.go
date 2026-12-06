package engine

import (
	"errors"
	"fmt"
)

func split(income int64, expected int64, rules []Rule) (Result, error) {
	if income < expected {
		return Result{}, fmt.Errorf("%w: got %d, need %d", ErrBelowExpected, income, expected)
	}
	priority, err := highestPriority(rules)
	if err != nil {
		return Result{Allocations: []Allocation{}, RemainderKobo: income}, nil
	}

}
func highestPriority(rules []Rule) (int, error) { // wrote a helper function to help sort out priority issues
	if len(rules) == 0 {
		return 0, errors.New("you have no rules for allocations yet")
	}
	min := rules[0].Priority
	for _, r := range rules {
		if r.Priority < min {
			min = r.Priority
		}
	}
	return min, nil
}
