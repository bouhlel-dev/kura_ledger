package ledger

import "errors"

var (
	// Errors raised while setting up accounts.
	ErrDuplicateAccount   = errors.New("ledger: duplicate account id")
	ErrInvalidAccountID   = errors.New("ledger: account id is required")
	ErrInvalidAccountType = errors.New("ledger: invalid account type")

	// Errors raised while posting a journal.
	ErrMissingJournalID  = errors.New("ledger: journal id is required")
	ErrEmptyJournal      = errors.New("ledger: journal has no entries")
	ErrDuplicateJournal  = errors.New("ledger: duplicate journal id")
	ErrUnknownAccount    = errors.New("ledger: unknown account")
	ErrAccountFrozen     = errors.New("ledger: account is frozen")
	ErrCurrencyMismatch  = errors.New("ledger: account currency does not match journal currency")
	ErrNonPositiveAmount = errors.New("ledger: entry amount must be positive")
	ErrInvalidDirection  = errors.New("ledger: invalid direction")
	ErrUnbalanced        = errors.New("ledger: journal does not balance")
	ErrOverdraft         = errors.New("ledger: account would go negative")
)
