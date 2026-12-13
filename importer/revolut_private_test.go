package importer

import (
	"encoding/csv"
	"os"
	"path/filepath"
	"testing"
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
