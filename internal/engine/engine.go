package engine

import (
	"errors"
	"fmt"
)

func split(income int64, expected int64, rules []Rule) (Result, error) {
	if income < expected {
		return Result{}, fmt.Errorf("%w: got %d, need %d", ErrBelowExpected, income, expected)
	}
	rule, err := highestPriority(rules)
	if err != nil {
		return Result{Allocations: []Allocation{}, RemainderKobo: income}, nil
	}

}
func highestPriority(rules []Rule) (Rule, error) { // wrote a helper function to help sort out priority issues
	if len(rules) == 0 {
		return 0, errors.New("you have no rules for allocations yet")
	}
	min := rules[0].Priority
	for _, r := range rules {
		if r.Priority < min {
			min = r.Priority
			rule = r
		}
	}
	return rule, nil // returned rule instead of an int, so i dont have to range in the split function again
}
