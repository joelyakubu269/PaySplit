package engine

import (
	"fmt"
)

func split(income int64, expected int64, rules []Rule) (Result, error) {
	if income < expected {
		return Result{}, fmt.Errorf("%w: got %d, need %d", ErrBelowExpected, income, expected)
	}

}
func lowestPriority(rules []Rule) (int, error) {

}
