package domain

import (
	"context"
	"testing"
)

// A small month on one account: opened at 500.00, one purchase, one
// payment in. The bank's closing balance is 1487.50.
func smallPlan() ImportPlan {
	return ImportPlan{
		Source: "revolut",
		Accounts: []ImportAccount{
			{Name: "Revolut", Type: Checking, Currency: "AUD", OpeningBalance: 50000, OpeningDate: "2026-11-01"},
		},
		Entries: []ImportEntry{
			{Fingerprints: []string{"revolut:a1"}, Kind: Expense, Date: "2026-11-02", Account: "Revolut",
				Amount: -1250, Payee: "Bakery Lane", Description: "Bakery Lane"},
			{Fingerprints: []string{"revolut:a2"}, Kind: Income, Date: "2026-11-03", Account: "Revolut",
				Amount: 100000, Payee: "Payment from Example Employer", Description: "Payment from Example Employer"},
		},
	}
}

func balanceOf(t *testing.T, l *Ledger, account string) int64 {
	t.Helper()
	a, err := l.Account(context.Background(), account)
	if err != nil {
		t.Fatal(err)
	}
	b, err := l.Balance(context.Background(), a.ID)
	if err != nil {
		t.Fatal(err)
	}
	return b.Minor
}

func TestImportCreatesTheAccountAndLandsOnTheBanksClosingBalance(t *testing.T) {
	l := newLedgerWith(t, "AUD")
	ctx := context.Background()

	res, err := l.Import(ctx, smallPlan(), true)
	if err != nil {
		t.Fatal(err)
	}
	if !res.Committed || len(res.NewAccounts) != 1 || len(res.New) != 2 {
		t.Errorf("result = %+v, want committed with 1 new account and 2 new entries", res)
	}
	if got := balanceOf(t, l, "Revolut"); got != 148750 {
		t.Errorf("balance = %d, want the bank's 148750", got)
	}
	txs, err := l.Transactions(ctx, Filter{})
	if err != nil {
		t.Fatal(err)
	}
	if len(txs) != 2 {
		t.Fatalf("transactions = %+v", txs)
	}
	for _, tx := range txs {
		if tx.Status != Cleared {
			t.Errorf("%s imported as %s, want cleared", tx.PayeeName, tx.Status)
		}
	}
}

func TestReimportingAnOverlappingExportOnlyAddsWhatIsNew(t *testing.T) {
	l := newLedgerWith(t, "AUD")
	ctx := context.Background()
	if _, err := l.Import(ctx, smallPlan(), true); err != nil {
		t.Fatal(err)
	}

	again, err := l.Import(ctx, smallPlan(), true)
	if err != nil {
		t.Fatal(err)
	}
	if len(again.New) != 0 || again.Duplicates != 2 || len(again.NewAccounts) != 0 {
		t.Errorf("same file again = %+v, want nothing new and 2 duplicates", again)
	}

	// The next export overlaps: it repeats the purchase and adds one more.
	next := smallPlan()
	next.Entries = []ImportEntry{
		next.Entries[0],
		{Fingerprints: []string{"revolut:a3"}, Kind: Expense, Date: "2026-11-04", Account: "Revolut",
			Amount: -500, Payee: "Corner Store", Description: "Corner Store"},
	}
	res, err := l.Import(ctx, next, true)
	if err != nil {
		t.Fatal(err)
	}
	if len(res.New) != 1 || res.Duplicates != 1 {
		t.Errorf("overlapping export = %+v, want 1 new and 1 duplicate", res)
	}
	if got := balanceOf(t, l, "Revolut"); got != 148250 {
		t.Errorf("balance = %d, want 148250", got)
	}
}

func TestARowDeletedAfterImportStaysGoneEvenOnceTheBinIsEmptied(t *testing.T) {
	l := newLedgerWith(t, "AUD")
	ctx := context.Background()
	if _, err := l.Import(ctx, smallPlan(), true); err != nil {
		t.Fatal(err)
	}
	txs, err := l.Transactions(ctx, Filter{})
	if err != nil {
		t.Fatal(err)
	}
	for _, tx := range txs {
		if tx.PayeeName == "Bakery Lane" {
			if err := l.SoftDelete(ctx, tx.ID); err != nil {
				t.Fatal(err)
			}
		}
	}
	// Thirty days on, the recycle bin is swept.
	if n, err := l.SweepDeleted(ctx, "2999-01-01T00:00:00Z"); err != nil || n != 1 {
		t.Fatalf("sweep removed %d (err %v), want 1", n, err)
	}

	res, err := l.Import(ctx, smallPlan(), true)
	if err != nil {
		t.Fatal(err)
	}
	if len(res.New) != 0 || res.Duplicates != 2 {
		t.Errorf("re-import after deleting = %+v, want the deleted row to stay gone", res)
	}
}

func TestCategoriesComeFromThePlanThenThePayeeAndTheRestAreCounted(t *testing.T) {
	l := newLedgerWith(t, "AUD")
	ctx := context.Background()

	// A payee the ledger already knows, booked to groceries by default, and
	// known by another spelling too.
	if _, err := l.AddAccount(ctx, Account{Name: "Cash", Type: Cash, Currency: "AUD", Active: true}); err != nil {
		t.Fatal(err)
	}
	if _, err := l.Add(ctx, Transaction{Kind: Expense, Date: "2026-10-01", Amount: -100, AccountID: "Cash", PayeeName: "Corner Store"}); err != nil {
		t.Fatal(err)
	}
	if _, err := l.UpdatePayee(ctx, Payee{ID: "Corner Store", Name: "Corner Store", Category: "Food / Groceries"}); err != nil {
		t.Fatal(err)
	}
	if _, err := l.AddAlias(ctx, "Corner Store", "CORNER STORE 0742 BRISBANE"); err != nil {
		t.Fatal(err)
	}

	plan := ImportPlan{
		Source:   "revolut",
		Accounts: []ImportAccount{{Name: "Revolut", Type: Checking, Currency: "AUD", OpeningBalance: 10000, OpeningDate: "2026-11-01"}},
		Entries: []ImportEntry{
			{Fingerprints: []string{"revolut:c1"}, Kind: Income, Date: "2026-11-02", Account: "Revolut", Amount: 42,
				Payee: "Revolut", Category: "Investment income / Interest"},
			{Fingerprints: []string{"revolut:c2"}, Kind: Expense, Date: "2026-11-03", Account: "Revolut", Amount: -500,
				Payee: "CORNER STORE 0742 BRISBANE"},
			{Fingerprints: []string{"revolut:c3"}, Kind: Expense, Date: "2026-11-04", Account: "Revolut", Amount: -900,
				Payee: "Somewhere New"},
		},
	}

	preview, err := l.Import(ctx, plan, false)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"Investment income / Interest", "Food / Groceries", ""}
	for i, w := range want {
		if preview.New[i].Category != w {
			t.Errorf("preview %s category = %q, want %q", preview.New[i].Payee, preview.New[i].Category, w)
		}
	}
	if preview.Uncategorised != 1 {
		t.Errorf("uncategorised = %d, want 1", preview.Uncategorised)
	}
	// A dry run writes nothing: no account, no transactions.
	if _, err := l.Account(ctx, "Revolut"); err == nil {
		t.Error("the dry run created the account")
	}

	if _, err := l.Import(ctx, plan, true); err != nil {
		t.Fatal(err)
	}
	cats, err := l.Categories(ctx)
	if err != nil {
		t.Fatal(err)
	}
	nameOf := map[string]string{}
	for _, c := range cats {
		nameOf[c.ID] = c.Name
	}
	txs, err := l.Transactions(ctx, Filter{})
	if err != nil {
		t.Fatal(err)
	}
	got := map[int64]string{}
	for _, tx := range txs {
		got[tx.Amount] = nameOf[tx.CategoryID]
	}
	if got[42] != "Interest" || got[-500] != "Groceries" || got[-900] != "Uncategorised" {
		t.Errorf("stored categories by amount = %v", got)
	}
}

func TestTransfersMoveMoneyBetweenTheAccountsTheImportCreates(t *testing.T) {
	l := newLedgerWith(t, "AUD")
	ctx := context.Background()
	plan := ImportPlan{
		Source: "revolut",
		Accounts: []ImportAccount{
			{Name: "Revolut", Type: Checking, Currency: "AUD", OpeningBalance: 50000, OpeningDate: "2026-11-01"},
			{Name: "Revolut Pockets", Type: Savings, Currency: "AUD", OpeningBalance: 10000, OpeningDate: "2026-11-01"},
			{Name: "Revolut Bitcoin", Type: Investment, Currency: "AUD", OpeningDate: "2026-11-01"},
		},
		Entries: []ImportEntry{
			{Fingerprints: []string{"revolut:t1", "revolut:t2"}, Kind: Transfer, Date: "2026-11-02",
				Account: "Revolut", CounterAccount: "Revolut Pockets", Amount: -4000},
			{Fingerprints: []string{"revolut:t3"}, Kind: Transfer, Date: "2026-11-03",
				Account: "Revolut", CounterAccount: "Revolut Bitcoin", Amount: -80},
		},
	}
	res, err := l.Import(ctx, plan, true)
	if err != nil {
		t.Fatal(err)
	}
	if res.Uncategorised != 0 {
		t.Errorf("transfers counted as uncategorised: %d", res.Uncategorised)
	}
	for name, want := range map[string]int64{"Revolut": 45920, "Revolut Pockets": 14000, "Revolut Bitcoin": 80} {
		if got := balanceOf(t, l, name); got != want {
			t.Errorf("%s = %d, want %d", name, got, want)
		}
	}
}
