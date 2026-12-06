package engine

import (
	"errors"
	"fmt"
)

func Split(income int64, expected int64, rules []Rule) (Result, error) {
	if income < expected {
		return Result{}, fmt.Errorf("%w: got %d, need %d", ErrBelowExpected, income, expected)
	}
	rule, err := highestPriority(rules)
	if err != nil {
		return Result{Allocations: []Allocation{}, RemainderKobo: income}, nil
	}
	rule.Allocation = income - rule.AmountKobo

}
func highestPriority(rules []Rule) ([]Rule, error) { // wrote a helper function to help sort out priority issues
	if len(rules) == 0 {
		return nil, errors.New("you have no rules for allocations yet")
	}
	rule := rules[0]

	min := rule.Priority
	priorities := []Rule{}
	for _, r := range rules {
		if r.Priority < min {
			min = r.Priority
			priorities = append(priorities, r)
		}
	}
	return priorities, nil // returned rule instead of an int, so i dont have to range in the split function again
}
