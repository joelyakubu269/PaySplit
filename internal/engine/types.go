package engine

import "errors"

type RuleType string // just created a custom type for the Ruletype ,in order to give specific rule type

const (
	RuleFixed   RuleType = "fixed"   // AmountKobo is used
	RulePercent RuleType = "percent" // BasisPoints is used (10000 = 100%)
)

type Rule struct {
	ID          string
	Type        RuleType
	AmountKobo  int64 // fixed rules only
	BasisPoints int64 // percent rules only
	Priority    int   // lowest first; ties broken by ID
}
type Allocation struct {
	Ruleid     string
	AmountKobo int64
}
type Result struct {
	Allocations   []Allocation
	RemainderKobo int64
}

var (
	ErrInvalidIncome  = errors.New("income must be greater than zero")
	ErrInvalidRule    = errors.New("invalid rule")
	ErrOverAllocated  = errors.New("rules allocate more than the income")
	ErrPercentOver100 = errors.New("percent rules total more than 100%")
	ErrOverflow       = errors.New("amount overflow")
	ErrInvariant      = errors.New("allocations plus remainder do not equal income")
	ErrBelowExpected  = errors.New("income is below the expected amount")
)
