package engine

import "errors"

// RuleType says how a rule's value is interpreted.
type RuleType string

const (
	RuleFixed   RuleType = "fixed"   // AmountKobo is used
	RulePercent RuleType = "percent" // BasisPoints is used
)

// Rule is one allocation instruction. Exactly one of AmountKobo or BasisPoints
// is set, depending on Type; the other must be zero (see Validate).
//
// It carries no label or destination: the engine decides how much, and the
// caller maps each allocation back to a destination using ID. ID is an opaque
// string because the database already guarantees uniqueness (ADR-012).
type Rule struct {
	ID          string
	Type        RuleType
	AmountKobo  int64 // fixed rules only
	BasisPoints int64 // percent rules only; 10000 = 100%
	Priority    int   // lowest first; ties broken by ID
}

// Allocation is the amount assigned to one rule.
type Allocation struct {
	RuleID     string
	AmountKobo int64
}

// Result is the output of Split.
// Invariant: the sum of Allocations plus RemainderKobo equals the income.
type Result struct {
	Allocations   []Allocation
	RemainderKobo int64
}

// Errors returned by the engine. Compare with errors.Is.
var (
	ErrInvalidIncome  = errors.New("income must be greater than zero")
	ErrBelowExpected  = errors.New("income is below the expected amount")
	ErrInvalidRule    = errors.New("invalid rule")
	ErrOverAllocated  = errors.New("rules allocate more than the income")
	ErrPercentOver100 = errors.New("percent rules total more than 100%")
	ErrOverflow       = errors.New("amount too large to calculate safely")
	ErrInvariant      = errors.New("allocations plus remainder do not equal income")
)
