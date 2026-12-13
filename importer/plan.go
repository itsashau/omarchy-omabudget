// Package importer turns a bank's CSV export into a Plan: what the ledger
// would need to hold for that file. It reads and decides; it never writes.
// Applying a plan, deduplicating against what is already there, and asking
// before anything is saved all belong to the ledger (Ledger.Import).
package importer

import "github.com/karamble/omarchy-omabudget/domain"

// The plan types belong to the ledger, which applies them; these names are
// what the parsers build.
type (
	Plan    = domain.ImportPlan
	Account = domain.ImportAccount
	Entry   = domain.ImportEntry
	Skip    = domain.ImportSkip
)
