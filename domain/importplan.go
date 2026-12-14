package domain

// CardTopUpAccount holds money a wallet such as PayPal took from a card
// until the card's own export shows where it came from. Once both exports
// are in, every top-up has been re-pointed to its card's account and this
// account is back to zero; what it still holds has not been matched.
const CardTopUpAccount = "Card top-ups to match"

// Match marks the entries that may pair across two exports: a wallet's
// top-up from a card, and the card's payment to that wallet.
const (
	MatchCardTopUp   = "card-topup"
	MatchCardPayment = "card-payment"
)

// ImportPlan is everything one bank export implies: the accounts its rows
// land on, one entry per transaction, and the rows left out. The importer
// package builds it from a file; Ledger.Import applies it.
type ImportPlan struct {
	Source   string          `json:"source"`
	Accounts []ImportAccount `json:"accounts"`
	Entries  []ImportEntry   `json:"entries"`
	Skipped  []ImportSkip    `json:"skipped"`
	// Flagged rows are imported but worth a look: a row type the parser
	// does not know yet, booked by its sign.
	Flagged []ImportSkip `json:"flagged,omitempty"`
}

// ImportAccount is one the export's rows land on, named the way the ledger
// shows it. The opening balance is what it held just before the export's
// first row, so a new account starts where the bank says it was.
type ImportAccount struct {
	Name           string      `json:"name"`
	Type           AccountType `json:"type"`
	Currency       string      `json:"currency"`
	OpeningBalance int64       `json:"openingBalance"` // minor units
	OpeningDate    string      `json:"openingDate"`
}

// ImportEntry is one transaction to be. Amount is signed from Account's point
// of view, in minor units, and already net of any fee the bank took with it.
type ImportEntry struct {
	// Fingerprints identify the export rows behind the entry, one per row; a
	// transfer the export shows as two rows has two. A row seen before is
	// recognised by its fingerprint and not imported twice.
	Fingerprints []string `json:"fingerprints"`
	Kind         Kind     `json:"kind"`
	Date         string   `json:"date"`
	Account      string   `json:"account"`
	// CounterAccount is where a transfer went to (Amount < 0) or came from.
	CounterAccount string `json:"counterAccount,omitempty"`
	Amount         int64  `json:"amount"`
	Payee          string `json:"payee,omitempty"`
	// Category is a "Parent / Child" path, set only where the row's meaning
	// is certain, such as interest; otherwise the payee's default applies.
	Category string `json:"category,omitempty"`
	// Description is the bank's own wording for the row.
	Description string `json:"description,omitempty"`
	Notes       string `json:"notes,omitempty"`
	// Match is MatchCardTopUp or MatchCardPayment where the entry may pair
	// with one from another bank's export.
	Match string `json:"match,omitempty"`
	// PairedWith names, on an entry Import paired, the transaction already
	// in the ledger it completes: its account and the bank's wording.
	PairedWith string `json:"pairedWith,omitempty"`
}

// ImportSkip is a row the plan leaves out, and why.
type ImportSkip struct {
	Line   int    `json:"line"`
	Reason string `json:"reason"`
}
