// Package importer turns a bank's CSV export into a Plan: what the ledger
// would need to hold for that file. It reads and decides; it never writes.
// Applying a plan, deduplicating against what is already there, and asking
// before anything is saved all belong to the ledger.
package importer

import "github.com/karamble/omarchy-omabudget/domain"

// Plan is everything one export file implies.
type Plan struct {
	Source   string
	Accounts []Account
	Entries  []Entry
	Skipped  []Skip
}

// Account is one the file's rows land on, named the way the ledger will show
// it. The opening balance is what it held just before the file's first row,
// so a new account starts where the bank says it was.
type Account struct {
	Name           string
	Type           domain.AccountType
	Currency       string
	OpeningBalance int64 // minor units
	OpeningDate    string
}

// Entry is one transaction to be. Amount is signed from Account's point of
// view, in minor units, and already net of any fee the bank took with it.
type Entry struct {
	// Fingerprints identify the export rows behind the entry, one per row; a
	// transfer the file shows as two rows has two. A row seen before is
	// recognised by its fingerprint and not imported twice.
	Fingerprints []string
	Kind         domain.Kind
	Date         string
	Account      string
	// CounterAccount is where a transfer went to (Amount < 0) or came from.
	CounterAccount string
	Amount         int64
	Payee          string
	// Category is set only where the row's meaning is certain, such as
	// interest; otherwise it is left to the payee's default or to the user.
	Category string
	// Description is the bank's own wording for the row.
	Description string
	Notes       string
}

// Skip is a row the plan leaves out, and why.
type Skip struct {
	Line   int
	Reason string
}
