package importer

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/karamble/omarchy-omabudget/db"
	"github.com/karamble/omarchy-omabudget/domain"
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

// TestRealRevolutAndPayPalEndTheSameInEitherOrder imports a real Revolut
// export and a real PayPal download into two throwaway ledgers, one in each
// order. Both must end on every bank's own closing balances, with nothing
// left waiting in the holding account, and identical to each other.
func TestRealRevolutAndPayPalEndTheSameInEitherOrder(t *testing.T) {
	paypals := realPayPalExports(t)
	revolutFiles, _ := filepath.Glob(filepath.Join("..", "testdata", "private", "account-statement_*.csv"))
	if len(revolutFiles) == 0 {
		t.Skip("no real Revolut exports in testdata/private")
	}
	revolutPath, paypalPath := revolutFiles[0], paypals[0]
	revolutPlan := func() Plan {
		f, err := os.Open(revolutPath)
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

	type ending struct {
		balances map[string]int64
		spent    int64
		paired   int
	}
	run := func(order ...func() Plan) ending {
		ctx := context.Background()
		d, err := db.Open(ctx, filepath.Join(t.TempDir(), "ledger.db"), db.Options{RateReference: "AUD"})
		if err != nil {
			t.Fatal(err)
		}
		defer d.Close()
		l := domain.New(d)
		var e ending
		for _, plan := range order {
			res, err := l.Import(ctx, plan(), true)
			if err != nil {
				t.Fatal(err)
			}
			e.paired += len(res.Paired)
		}
		accounts, err := l.Accounts(ctx)
		if err != nil {
			t.Fatal(err)
		}
		e.balances = map[string]int64{}
		for _, a := range accounts {
			b, err := l.Balance(ctx, a.ID)
			if err != nil {
				t.Fatal(err)
			}
			e.balances[a.Name] = b.Minor
		}
		txs, err := l.Transactions(ctx, domain.Filter{})
		if err != nil {
			t.Fatal(err)
		}
		for _, tx := range txs {
			if tx.Kind == domain.Expense {
				e.spent += tx.Amount
			}
		}
		return e
	}
	paypalPlan := func() Plan { return parsePayPalFile(t, paypalPath) }

	revFirst := run(revolutPlan, paypalPlan)
	payFirst := run(paypalPlan, revolutPlan)

	closing := closingBalances(t, revolutPath)
	for _, e := range []ending{revFirst, payFirst} {
		for product, want := range closing {
			name := revolutProducts[product].name
			if e.balances[name] != want {
				t.Errorf("%s = %d, Revolut says %d", name, e.balances[name], want)
			}
		}
		if e.balances[domain.CardTopUpAccount] != 0 {
			t.Errorf("%d still waiting to be matched", e.balances[domain.CardTopUpAccount])
		}
	}
	if revFirst.spent != payFirst.spent || revFirst.paired != payFirst.paired || len(revFirst.balances) > len(payFirst.balances) {
		t.Errorf("the two orders differ: spent %d vs %d, paired %d vs %d",
			revFirst.spent, payFirst.spent, revFirst.paired, payFirst.paired)
	}
	for name, b := range revFirst.balances {
		if payFirst.balances[name] != b {
			t.Errorf("%s: %d one way, %d the other", name, b, payFirst.balances[name])
		}
	}
	t.Logf("paired %d top-ups each way; accounts %d vs %d", revFirst.paired, len(revFirst.balances), len(payFirst.balances))
}
