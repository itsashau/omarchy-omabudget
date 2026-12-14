package importer

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// realPayPalExports are the PayPal downloads kept in testdata/private (never
// committed). PayPal names them after the account, with a .CSV extension.
func realPayPalExports(t *testing.T) []string {
	t.Helper()
	all, _ := filepath.Glob(filepath.Join("..", "testdata", "private", "*"))
	var out []string
	for _, f := range all {
		if strings.EqualFold(filepath.Ext(f), ".csv") && !strings.HasPrefix(filepath.Base(f), "account-statement_") {
			out = append(out, f)
		}
	}
	if len(out) == 0 {
		t.Skip("no real PayPal exports in testdata/private")
	}
	return out
}

func parsePayPalFile(t *testing.T, path string) Plan {
	t.Helper()
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	p, err := ParsePayPal(f)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

// TestRealPayPalExportsReproducePayPalsClosingBalance: the wallet's opening
// balance plus everything the plan puts on it must be PayPal's own balance
// after the file's last row.
func TestRealPayPalExportsReproducePayPalsClosingBalance(t *testing.T) {
	for _, path := range realPayPalExports(t) {
		t.Run(filepath.Base(path), func(t *testing.T) {
			p := parsePayPalFile(t, path)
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
			f, err := os.Open(path)
			if err != nil {
				t.Fatal(err)
			}
			defer f.Close()
			rows, err := readTable(f, []string{"Balance"})
			if err != nil {
				t.Fatal(err)
			}
			closing, err := minor(rows[len(rows)-1].get("Balance"), "AUD")
			if err != nil {
				t.Fatal(err)
			}
			if total[paypalAccount] != closing {
				t.Errorf("PayPal: plan ends at %d, PayPal says %d", total[paypalAccount], closing)
			}
			t.Logf("%d entries, %d flagged, %d skipped", len(p.Entries), len(p.Flagged), len(p.Skipped))
		})
	}
}
