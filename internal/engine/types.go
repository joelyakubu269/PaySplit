package engine

import "errors"

// This file only DEFINES things: the shapes of our data and the errors we can return.
// There is no logic here. The logic lives in engine.go.
//
// The engine is "pure": it never touches the database, the network or HTTP.
// That is why this file imports nothing except "errors" from the standard library,
// and why nothing here has JSON tags (JSON belongs to the handlers, not the engine).

// RuleType says HOW a rule's value should be read.
// We make it its own type (instead of a plain string) so the compiler helps us:
// writing RuleFixd by mistake is a compile error, but writing "fixd" would not be.
type RuleType string

const (
	RuleFixed   RuleType = "fixed"   // use AmountKobo
	RulePercent RuleType = "percent" // use BasisPoints
)

// Rule is ONE instruction: "allocate this much, in this order".
//
// Every Rule has BOTH value fields (AmountKobo and BasisPoints) because a Go struct
// always has the same fields. But Type tells us which one counts. The other stays 0.
//
//	mum   := Rule{ID: "mum",   Type: RuleFixed,   AmountKobo: 10000000, Priority: 1}
//	other := Rule{ID: "other", Type: RulePercent, BasisPoints: 1000,    Priority: 4}
//
// Notice there is no label and no destination here. The engine does not care WHO gets
// the money, only HOW MUCH. The service matches results back to destinations using ID.
//
// ID is a plain string, not a uuid.UUID. The database generates the UUID and guarantees
// it is unique, so the engine just treats it as an opaque tag (see ADR-012).
type Rule struct {
	ID          string
	Type        RuleType
	AmountKobo  int64 // fixed rules only. Money is always int64 kobo, never a float.
	BasisPoints int64 // percent rules only. 10000 = 100%, so 1000 = 10%.
	Priority    int   // lowest number is handled first; ties are broken by ID
}

// Allocation is the answer for ONE rule: "this rule gets this many kobo".
// One rule in -> exactly one Allocation out.
type Allocation struct {
	RuleID     string
	AmountKobo int64
}

// Result is everything Split returns.
//
// The golden rule (the "invariant"):
//
//	sum(Allocations) + RemainderKobo == income
//
// RemainderKobo is the one thing with no rule behind it: whatever nobody claimed,
// including any fractions of a kobo that were rounded down.
type Result struct {
	Allocations   []Allocation
	RemainderKobo int64
}

// Errors are package-level variables so callers can check them with errors.Is(err, ErrX)
// and tests can assert on them, instead of comparing error text.
var (
	ErrInvalidIncome  = errors.New("income must be greater than zero")
	ErrBelowExpected  = errors.New("income is below the expected amount")
	ErrInvalidRule    = errors.New("invalid rule")
	ErrOverAllocated  = errors.New("rules allocate more than the income")
	ErrPercentOver100 = errors.New("percent rules total more than 100%")
	ErrOverflow       = errors.New("amount too large to calculate safely")
	ErrInvariant      = errors.New("allocations plus remainder do not equal income")
)
