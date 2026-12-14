package domain

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/karamble/omarchy-omabudget/db"
	"github.com/karamble/omarchy-omabudget/money"
)

// ImportResult is what applying a plan did, or, on a dry run, would do.
type ImportResult struct {
	// Source is the bank the export was read as.
	Source      string          `json:"source"`
	Committed   bool            `json:"committed"`
	NewAccounts []ImportAccount `json:"newAccounts"`
	New         []ImportEntry   `json:"new"`
	// Paired entries are not written as transactions of their own: each is
	// the other half of one already in the ledger, which it completes. A
	// wallet's card top-up turns the card's payment into a transfer; a
	// card's payment re-points a top-up waiting in CardTopUpAccount.
	Paired []ImportEntry `json:"paired"`
	// Duplicates counts entries already imported from an earlier export.
	Duplicates int `json:"duplicates"`
	// Uncategorised counts new entries, transfers aside, that no category
	// was found for: what is left to sort by hand.
	Uncategorised int          `json:"uncategorised"`
	Skipped       []ImportSkip `json:"skipped"`
	// Flagged are worth a look: rows the parser booked by guess, and
	// halves that more than one candidate fitted, left unpaired.
	Flagged []ImportSkip `json:"flagged,omitempty"`
}

// importStep is one entry and what to do with it.
type importStep struct {
	entry      ImportEntry
	categoryID string
	// pairWith is the transaction already in the ledger this entry
	// completes; empty means write the entry as its own transaction.
	pairWith string
}

// Import applies a plan. With commit false nothing is written and the result
// is the preview: what committing would do.
func (l *Ledger) Import(ctx context.Context, p ImportPlan, commit bool) (ImportResult, error) {
	res := ImportResult{Source: p.Source, Committed: commit, Skipped: p.Skipped, Flagged: p.Flagged}
	cats, err := l.newCategoryFinder(ctx)
	if err != nil {
		return ImportResult{}, err
	}

	var steps []importStep
	claimed := map[string]bool{} // ledger transactions paired during this run
	for _, e := range p.Entries {
		seen, err := l.imported(ctx, e.Fingerprints)
		if err != nil {
			return ImportResult{}, err
		}
		if seen {
			res.Duplicates++
			continue
		}
		if e.Match != "" {
			partners, err := l.partners(ctx, e, claimed)
			if err != nil {
				return ImportResult{}, err
			}
			switch len(partners) {
			case 0:
			case 1:
				claimed[partners[0]] = true
				if e.PairedWith, err = l.describe(ctx, partners[0]); err != nil {
					return ImportResult{}, err
				}
				res.Paired = append(res.Paired, e)
				steps = append(steps, importStep{entry: e, pairWith: partners[0]})
				continue
			default:
				res.Flagged = append(res.Flagged, ImportSkip{Reason: fmt.Sprintf(
					"%s on %s: %d card payments fit it equally, so it is left unpaired; pair it by hand",
					money.New(-e.Amount, "AUD"), e.Date, len(partners))})
			}
		}
		step := importStep{entry: e}
		if e.Kind != Transfer {
			step.categoryID, step.entry.Category = cats.find(e)
			if step.categoryID == "" {
				res.Uncategorised++
			}
		}
		res.New = append(res.New, step.entry)
		steps = append(steps, step)
	}

	// An account is created only for something that will land on it: a
	// wallet whose every top-up paired needs no holding account.
	needed := map[string]bool{}
	for _, s := range steps {
		e := s.entry
		switch {
		case s.pairWith == "":
			needed[e.Account], needed[e.CounterAccount] = true, true
		case e.Match == MatchCardTopUp:
			needed[e.CounterAccount] = true
		default:
			needed[e.Account] = true
		}
	}
	for _, a := range p.Accounts {
		if !needed[a.Name] {
			continue
		}
		_, err := l.Account(ctx, a.Name)
		if err == nil {
			continue
		}
		if !errors.Is(err, db.ErrNotFound) {
			return ImportResult{}, err
		}
		res.NewAccounts = append(res.NewAccounts, a)
	}

	if !commit {
		return res, nil
	}
	for _, a := range res.NewAccounts {
		if _, err := l.AddAccount(ctx, Account{
			Name: a.Name, Type: a.Type, Currency: a.Currency,
			OpeningBalance: a.OpeningBalance, OpeningDate: a.OpeningDate,
			Active: true, IncludeInNetWorth: true,
		}); err != nil {
			return ImportResult{}, err
		}
	}
	// Each write files the entry's fingerprints in the same database
	// transaction, so an import cut short can simply be run again: what
	// landed is recognised.
	for _, s := range steps {
		var err error
		if s.pairWith != "" {
			err = l.pair(ctx, s.entry, s.pairWith)
		} else {
			err = l.write(ctx, s.entry, s.categoryID)
		}
		if err != nil {
			return ImportResult{}, err
		}
	}
	return res, nil
}

// write adds an entry as a transaction of its own.
func (l *Ledger) write(ctx context.Context, e ImportEntry, categoryID string) error {
	_, err := l.add(ctx, Transaction{
		Kind: e.Kind, Date: e.Date, Amount: e.Amount, CategoryID: categoryID,
		AccountID: e.Account, CounterAccountID: e.CounterAccount,
		PayeeName: e.Payee, Description: e.Description, Notes: e.Notes,
		Status: Cleared,
	}, func(tx *sql.Tx, id string) error {
		// A half that found no partner waits for one, marked by its kind.
		return l.fileFingerprints(ctx, tx, e.Fingerprints, id, e.Match)
	})
	return err
}

// pair completes the ledger transaction id with entry e, its other half.
func (l *Ledger) pair(ctx context.Context, e ImportEntry, id string) error {
	t, err := l.Get(ctx, id)
	if err != nil {
		return err
	}
	switch e.Match {
	case MatchCardTopUp:
		// The card's payment was to the wallet, not a purchase: the
		// wallet's own export carries the purchase, with the merchant.
		t.Kind, t.CounterAccountID = Transfer, e.CounterAccount
		t.CategoryID, t.PayeeName, t.Splits = "", "", nil
	case MatchCardPayment:
		// The top-up waiting in the holding account came from this card.
		t.AccountID = e.Account
		if t.Description == "" {
			t.Description = e.Description
		}
	default:
		return fmt.Errorf("cannot pair an entry marked %q", e.Match)
	}
	_, err = l.update(ctx, t, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, `UPDATE import_fingerprints SET match='' WHERE transaction_id=?`, id); err != nil {
			return err
		}
		return l.fileFingerprints(ctx, tx, e.Fingerprints, id, "")
	})
	return err
}

func (l *Ledger) fileFingerprints(ctx context.Context, tx *sql.Tx, fingerprints []string, id, match string) error {
	for _, fp := range fingerprints {
		if _, err := tx.ExecContext(ctx, `INSERT INTO import_fingerprints (fingerprint, transaction_id, imported_at, match)
			VALUES (?,?,?,?)`, fp, id, l.stamp(), match); err != nil {
			return err
		}
	}
	return nil
}

// partners lists the ledger transactions still waiting for the other half
// that e is: the same money, a day either side at most (the ledger keeps
// dates, not times), not yet paired, and not claimed earlier in this run.
func (l *Ledger) partners(ctx context.Context, e ImportEntry, claimed map[string]bool) ([]string, error) {
	day, err := time.Parse("2006-01-02", e.Date)
	if err != nil {
		return nil, fmt.Errorf("date %q must be YYYY-MM-DD", e.Date)
	}
	from, to := day.AddDate(0, 0, -1).Format("2006-01-02"), day.AddDate(0, 0, 1).Format("2006-01-02")
	q := `SELECT DISTINCT t.id FROM transactions t JOIN import_fingerprints f ON f.transaction_id=t.id
		WHERE t.deleted_at IS NULL AND t.amount=? AND t.date BETWEEN ? AND ? AND f.match=?`
	args := []any{e.Amount, from, to}
	switch e.Match {
	case MatchCardTopUp:
		q += ` AND t.kind='expense'`
		args = append(args, MatchCardPayment)
	case MatchCardPayment:
		q += ` AND t.kind='transfer'`
		args = append(args, MatchCardTopUp)
	default:
		return nil, nil
	}
	rows, err := l.db.QueryContext(ctx, q+` ORDER BY t.id`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		if !claimed[id] {
			out = append(out, id)
		}
	}
	return out, rows.Err()
}

// describe names a transaction for a person checking a pairing: the account
// it is on and the bank's wording for it.
func (l *Ledger) describe(ctx context.Context, id string) (string, error) {
	t, err := l.Get(ctx, id)
	if err != nil {
		return "", err
	}
	a, err := l.Account(ctx, t.AccountID)
	if err != nil {
		return "", err
	}
	what := t.Description
	if what == "" {
		what = t.PayeeName
	}
	if what == "" && t.Kind == Transfer {
		counter, err := l.Account(ctx, t.CounterAccountID)
		if err != nil {
			return "", err
		}
		return a.Name + " → " + counter.Name, nil
	}
	return fmt.Sprintf("%s: %q", a.Name, what), nil
}

// imported reports whether any of an entry's export rows came in before.
func (l *Ledger) imported(ctx context.Context, fingerprints []string) (bool, error) {
	for _, fp := range fingerprints {
		var n int
		if err := l.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM import_fingerprints WHERE fingerprint=?`, fp).Scan(&n); err != nil {
			return false, err
		}
		if n > 0 {
			return true, nil
		}
	}
	return false, nil
}

// categoryFinder picks an imported entry's category: the one the plan names,
// else the payee's default (an alias counts as its payee), else none. It
// reads categories and payees once per import, not once per row.
type categoryFinder struct {
	all    []Category
	payees []Payee
}

func (l *Ledger) newCategoryFinder(ctx context.Context) (categoryFinder, error) {
	all, err := l.Categories(ctx)
	if err != nil {
		return categoryFinder{}, err
	}
	payees, err := l.Payees(ctx)
	if err != nil {
		return categoryFinder{}, err
	}
	return categoryFinder{all: all, payees: payees}, nil
}

// find returns the category's id and its "Parent / Child" path, or two empty
// strings. A category the plan names that this ledger no longer has, renamed
// or removed, falls through to the payee rather than stopping the import.
func (f categoryFinder) find(e ImportEntry) (id, path string) {
	if e.Category != "" {
		if c, err := matchCategory(f.all, e.Category, false); err == nil {
			return c.ID, pathOfCategory(c)
		}
	}
	if p, ok := f.payee(e.Payee); ok && p.Category != "" {
		for _, c := range f.all {
			if c.ID == p.Category {
				return c.ID, pathOfCategory(c)
			}
		}
	}
	return "", ""
}

func (f categoryFinder) payee(name string) (Payee, bool) {
	name = strings.TrimSpace(name)
	for _, p := range f.payees {
		if strings.EqualFold(p.Name, name) {
			return p, true
		}
	}
	for _, p := range f.payees {
		for _, a := range p.Aliases {
			if strings.EqualFold(a, name) {
				return p, true
			}
		}
	}
	return Payee{}, false
}
