package ledger

import (
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
)

func TestValidate_Balanced(t *testing.T) {
	w1, w2 := uuid.New(), uuid.New()
	entries := []Entry{
		{WalletID: w1, Direction: Debit, AmountKobo: 1000},
		{WalletID: w2, Direction: Credit, AmountKobo: 1000},
	}
	assert.NoError(t, validate(entries))
}

func TestValidate_Unbalanced(t *testing.T) {
	w1, w2 := uuid.New(), uuid.New()
	entries := []Entry{
		{WalletID: w1, Direction: Debit, AmountKobo: 1000},
		{WalletID: w2, Direction: Credit, AmountKobo: 999},
	}
	assert.ErrorIs(t, validate(entries), ErrNotBalanced)
}

func TestValidate_RejectsBadInput(t *testing.T) {
	w := uuid.New()
	assert.ErrorIs(t, validate(nil), ErrNoEntries)
	assert.ErrorIs(t, validate([]Entry{{WalletID: uuid.Nil, Direction: Debit, AmountKobo: 1}}), ErrBadWallet)
	assert.ErrorIs(t, validate([]Entry{{WalletID: w, Direction: Debit, AmountKobo: 0}}), ErrBadAmount)
	assert.ErrorIs(t, validate([]Entry{{WalletID: w, Direction: "sideways", AmountKobo: 1}}), ErrNotBalanced)
}

// A multi-way split must balance: one debit equals the sum of its credits.
func TestValidate_MultiWay(t *testing.T) {
	w := uuid.New()
	entries := []Entry{
		{WalletID: w, Direction: Debit, AmountKobo: 60_000_000},
		{WalletID: uuid.New(), Direction: Credit, AmountKobo: 10_000_000},
		{WalletID: uuid.New(), Direction: Credit, AmountKobo: 5_000_000},
		{WalletID: uuid.New(), Direction: Credit, AmountKobo: 45_000_000},
	}
	assert.NoError(t, validate(entries))
}
