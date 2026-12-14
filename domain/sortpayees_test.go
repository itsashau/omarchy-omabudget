package domain

import (
	"context"
	"testing"
)

// sortingLedger has an account and a few imported-looking rows: two
// uncategorised purchases at one shop, one at another, one already booked,
// one deleted, and an uncategorised payment in.
func sortingLedger(t *testing.T) *Ledger {
	t.Helper()
	l := newLedgerWith(t, "AUD")
	ctx := context.Background()
	if _, err := l.AddAccount(ctx, Account{Name: "Revolut", Type: Checking, Currency: "AUD", OpeningBalance: 100000, Active: true}); err != nil {
		t.Fatal(err)
	}
	add := func(kind Kind, amount int64, payee, category string) Transaction {
		tx, err := l.Add(ctx, Transaction{Kind: kind, Date: "2026-11-02", Amount: amount, AccountID: "Revolut",
			PayeeName: payee, CategoryID: category})
		if err != nil {
			t.Fatal(err)
		}
		return tx
	}
	add(Expense, -1200, "Corner Store", "")
	add(Expense, -800, "Corner Store", "")
	add(Expense, -1799, "Steam", "")
	add(Expense, -4500, "Fuel Co", "Transport / Fuel")
	gone := add(Expense, -999, "Gone Shop", "")
	if err := l.SoftDelete(ctx, gone.ID); err != nil {
		t.Fatal(err)
	}
	add(Income, 150000, "Payment from Example Employer", "")
	return l
}

func TestUncategorisedPayeesListsWhatIsLeftToSort(t *testing.T) {
	l := sortingLedger(t)
	got, err := l.UncategorisedPayees(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]UncategorisedPayee{
		"Corner Store":                  {Name: "Corner Store", Kind: Expense, Count: 2, Total: -2000},
		"Steam":                         {Name: "Steam", Kind: Expense, Count: 1, Total: -1799},
		"Payment from Example Employer": {Name: "Payment from Example Employer", Kind: Income, Count: 1, Total: 150000},
	}
	if len(got) != len(want) {
		t.Fatalf("got %+v", got)
	}
	for _, p := range got {
		w, ok := want[p.Name]
		w.PayeeID = p.PayeeID
		if !ok || p != w || p.PayeeID == "" {
			t.Errorf("%+v, want %+v", p, w)
		}
	}
	// Most money first: the sort that pays off soonest comes first.
	if got[0].Name != "Payment from Example Employer" || got[1].Name != "Corner Store" {
		t.Errorf("order = %s, %s, %s", got[0].Name, got[1].Name, got[2].Name)
	}
}

func TestCategorisingAPayeeSortsItsRowsAndTeachesTheNextImport(t *testing.T) {
	l := sortingLedger(t)
	ctx := context.Background()

	n, err := l.CategorisePayee(ctx, "Corner Store", "Food / Groceries")
	if err != nil {
		t.Fatal(err)
	}
	if n != 2 {
		t.Errorf("applied to %d rows, want 2", n)
	}
	p, err := l.Payee(ctx, "Corner Store")
	if err != nil {
		t.Fatal(err)
	}
	groceries, err := l.Category(ctx, "Food / Groceries")
	if err != nil {
		t.Fatal(err)
	}
	if p.Category != groceries.ID {
		t.Errorf("default = %q, want groceries", p.Category)
	}
	left, err := l.UncategorisedPayees(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, u := range left {
		if u.Name == "Corner Store" {
			t.Errorf("Corner Store still listed: %+v", u)
		}
	}
	// A booked row of the same payee is left as booked.
	if _, err := l.CategorisePayee(ctx, "Fuel Co", "Food / Groceries"); err != nil {
		t.Fatal(err)
	}
	txs, err := l.Transactions(ctx, Filter{})
	if err != nil {
		t.Fatal(err)
	}
	for _, tx := range txs {
		if tx.PayeeName == "Fuel Co" && tx.CategoryID == groceries.ID {
			t.Error("a row already booked to fuel was moved")
		}
	}
}

func TestACategoryOnlySortsRowsGoingItsWay(t *testing.T) {
	l := sortingLedger(t)
	// Salary is income; an expense category cannot be what it was.
	_, err := l.CategorisePayee(context.Background(), "Payment from Example Employer", "Food / Groceries")
	if err == nil {
		t.Error("an expense category was accepted for a payee whose uncategorised rows are all income")
	}
}
