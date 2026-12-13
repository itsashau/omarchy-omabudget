package importer

import (
	"context"
	"encoding/csv"
	"os"
	"path/filepath"
	"testing"

	"github.com/karamble/omarchy-omabudget/db"
	"github.com/karamble/omarchy-omabudget/domain"
)

// TestRealExportsReproduceTheBanksClosingBalances runs every real Revolut
// export kept in testdata/private (never committed). Each account's opening
// balance plus everything the plan puts on it must land on the bank's own
// closing balance for that product: a figure from Revolut, not from this
// code. With no private exports present it skips.
func TestRealExportsReproduceTheBanksClosingBalances(t *testing.T) {
	files, _ := filepath.Glob(filepath.Join("..", "testdata", "private", "account-statement_*.csv"))
	if len(files) == 0 {
		t.Skip("no real Revolut exports in testdata/private")
	}
	for _, path := range files {
		t.Run(filepath.Base(path), func(t *testing.T) {
			f, err := os.Open(path)
			if err != nil {
				t.Fatal(err)
			}
			defer f.Close()
			p, err := ParseRevolut(f)
			if err != nil {
				t.Fatal(err)
			}

			total := map[string]int64{}
			for _, a := range p.Accounts {
				total[a.Name] = a.OpeningBalance
			}
			for _, e := range p.Entries {
				total[e.Account] += e.Amount
				if e.CounterAccount != "" {
					total[e.CounterAccount] -= e.Amount
				}
			}

			for product, closing := range closingBalances(t, path) {
				name := revolutProducts[product].name
				if total[name] != closing {
					t.Errorf("%s: plan ends at %d, Revolut says %d", name, total[name], closing)
				}
			}
			t.Logf("%d entries, %d skipped, accounts %v", len(p.Entries), len(p.Skipped), total)
		})
	}
}

// closingBalances reads the last completed AUD balance of each product
// straight from the file, independently of the parser.
func closingBalances(t *testing.T, path string) map[string]int64 {
	t.Helper()
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	records, err := csv.NewReader(f).ReadAll()
	if err != nil {
		t.Fatal(err)
	}
	col := map[string]int{}
	for i, h := range records[0] {
		col[h] = i
	}
	out := map[string]int64{}
	for _, rec := range records[1:] {
		if rec[col["State"]] != "COMPLETED" || rec[col["Currency"]] != "AUD" {
			continue
		}
		b, err := minor(rec[col["Balance"]], "AUD")
		if err != nil {
			t.Fatal(err)
		}
		out[rec[col["Product"]]] = b
	}
	return out
}

// TestRealExportsImportIntoALedgerOnceOnly applies every real export to a
// fresh, throwaway ledger: each account's balance there must be the bank's
// closing balance, and importing the same file again must add nothing.
func TestRealExportsImportIntoALedgerOnceOnly(t *testing.T) {
	files, _ := filepath.Glob(filepath.Join("..", "testdata", "private", "account-statement_*.csv"))
	if len(files) == 0 {
		t.Skip("no real Revolut exports in testdata/private")
	}
	for _, path := range files {
		t.Run(filepath.Base(path), func(t *testing.T) {
			ctx := context.Background()
			d, err := db.Open(ctx, filepath.Join(t.TempDir(), "ledger.db"), db.Options{RateReference: "AUD"})
			if err != nil {
				t.Fatal(err)
			}
			defer d.Close()
			l := domain.New(d)

			plan := func() Plan {
				f, err := os.Open(path)
				if err != nil {
					t.Fatal(err)
				}
				defer f.Close()
				p, err := ParseRevolut(f)
				if err != nil {
					t.Fatal(err)
				}
				return p
			}
			first, err := l.Import(ctx, plan(), true)
			if err != nil {
				t.Fatal(err)
			}
			for product, closing := range closingBalances(t, path) {
				a, err := l.Account(ctx, revolutProducts[product].name)
				if err != nil {
					t.Fatal(err)
				}
				b, err := l.Balance(ctx, a.ID)
				if err != nil {
					t.Fatal(err)
				}
				if b.Minor != closing {
					t.Errorf("%s: ledger holds %d, Revolut says %d", a.Name, b.Minor, closing)
				}
			}
			again, err := l.Import(ctx, plan(), true)
			if err != nil {
				t.Fatal(err)
			}
			if len(again.New) != 0 || again.Duplicates != len(first.New) {
				t.Errorf("second import: %d new, %d duplicates; want 0 and %d", len(again.New), again.Duplicates, len(first.New))
			}
			t.Logf("imported %d, uncategorised %d, duplicates on re-import %d", len(first.New), first.Uncategorised, again.Duplicates)
		})
	}
}
