package domain

import (
	"context"
	"database/sql"
	"errors"
	"strings"

	"github.com/karamble/omarchy-omabudget/db"
)

// ImportResult is what applying a plan did, or, on a dry run, would do.
type ImportResult struct {
	Committed   bool            `json:"committed"`
	NewAccounts []ImportAccount `json:"newAccounts"`
	New         []ImportEntry   `json:"new"`
	// Duplicates counts entries already imported from an earlier export.
	Duplicates int `json:"duplicates"`
	// Uncategorised counts new entries, transfers aside, that no category
	// was found for: what is left to sort by hand.
	Uncategorised int          `json:"uncategorised"`
	Skipped       []ImportSkip `json:"skipped"`
}

// Import applies a plan. With commit false nothing is written and the result
// is the preview: what committing would do.
func (l *Ledger) Import(ctx context.Context, p ImportPlan, commit bool) (ImportResult, error) {
	res := ImportResult{Committed: commit, Skipped: p.Skipped}
	for _, a := range p.Accounts {
		_, err := l.Account(ctx, a.Name)
		if err == nil {
			continue
		}
		if !errors.Is(err, db.ErrNotFound) {
			return ImportResult{}, err
		}
		res.NewAccounts = append(res.NewAccounts, a)
	}
	cats, err := l.newCategoryFinder(ctx)
	if err != nil {
		return ImportResult{}, err
	}
	var categoryIDs []string
	for _, e := range p.Entries {
		seen, err := l.imported(ctx, e.Fingerprints)
		if err != nil {
			return ImportResult{}, err
		}
		if seen {
			res.Duplicates++
			continue
		}
		id := ""
		if e.Kind != Transfer {
			id, e.Category = cats.find(e)
			if id == "" {
				res.Uncategorised++
			}
		}
		categoryIDs = append(categoryIDs, id)
		res.New = append(res.New, e)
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
	// Each transaction is filed with its fingerprints in one write, so an
	// import cut short can simply be run again: what landed is recognised.
	for i, e := range res.New {
		fingerprints := e.Fingerprints
		if _, err := l.add(ctx, Transaction{
			Kind: e.Kind, Date: e.Date, Amount: e.Amount, CategoryID: categoryIDs[i],
			AccountID: e.Account, CounterAccountID: e.CounterAccount,
			PayeeName: e.Payee, Description: e.Description, Notes: e.Notes,
			Status: Cleared,
		}, func(tx *sql.Tx, id string) error {
			for _, fp := range fingerprints {
				if _, err := tx.ExecContext(ctx, `INSERT INTO import_fingerprints (fingerprint, transaction_id, imported_at)
					VALUES (?,?,?)`, fp, id, l.stamp()); err != nil {
					return err
				}
			}
			return nil
		}); err != nil {
			return ImportResult{}, err
		}
	}
	return res, nil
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
