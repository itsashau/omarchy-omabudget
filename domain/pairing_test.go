package domain

import (
	"context"
	"testing"
)

// One purchase seen from both sides: Revolut shows its pocket card paying
// "Steam" 17.99 on 3 Nov; PayPal shows the merchant and the card top-up
// that funded it.
func revolutSide() ImportPlan {
	return ImportPlan{
		Source:   "revolut",
		Accounts: []ImportAccount{{Name: "Revolut Pockets", Type: Savings, Currency: "AUD", OpeningBalance: 20000, OpeningDate: "2026-11-01"}},
		Entries: []ImportEntry{
			{Fingerprints: []string{"revolut:r1"}, Kind: Expense, Date: "2026-11-03", Account: "Revolut Pockets",
				Amount: -1799, Payee: "Steam", Description: "Steam", Match: MatchCardPayment},
		},
	}
}

func paypalSide() ImportPlan {
	return ImportPlan{
		Source: "paypal",
		Accounts: []ImportAccount{
			{Name: "PayPal", Type: Checking, Currency: "AUD", OpeningDate: "2026-11-03"},
			{Name: CardTopUpAccount, Type: Checking, Currency: "AUD", OpeningDate: "2026-11-03"},
		},
		Entries: []ImportEntry{
			{Fingerprints: []string{"paypal:PAY1"}, Kind: Expense, Date: "2026-11-03", Account: "PayPal",
				Amount: -1799, Payee: "Game Shop", Description: "Pre-approved payment"},
			{Fingerprints: []string{"paypal:DEP1"}, Kind: Transfer, Date: "2026-11-03", Account: CardTopUpAccount,
				CounterAccount: "PayPal", Amount: -1799, Match: MatchCardTopUp},
		},
	}
}

// spending is what the ledger counts as spent: expenses only.
func spending(t *testing.T, l *Ledger) (total int64, payees []string) {
	t.Helper()
	txs, err := l.Transactions(context.Background(), Filter{})
	if err != nil {
		t.Fatal(err)
	}
	for _, tx := range txs {
		if tx.Kind == Expense {
			total += tx.Amount
			payees = append(payees, tx.PayeeName)
		}
	}
	return total, payees
}

func mustImport(t *testing.T, l *Ledger, p ImportPlan) ImportResult {
	t.Helper()
	res, err := l.Import(context.Background(), p, true)
	if err != nil {
		t.Fatal(err)
	}
	return res
}

func TestPayPalAfterRevolutTurnsTheCardPaymentIntoATransfer(t *testing.T) {
	l := newLedgerWith(t, "AUD")
	mustImport(t, l, revolutSide())
	res := mustImport(t, l, paypalSide())

	if len(res.Paired) != 1 || len(res.New) != 1 {
		t.Fatalf("paypal import: %d paired, %d new; want 1 and 1", len(res.Paired), len(res.New))
	}
	// The preview says what each half was paired with, so it can be checked.
	if got := res.Paired[0].PairedWith; got != `Revolut Pockets: "Steam"` {
		t.Errorf("paired with %q", got)
	}
	total, payees := spending(t, l)
	if total != -1799 || len(payees) != 1 || payees[0] != "Game Shop" {
		t.Errorf("spending = %d by %v, want 17.99 once, at Game Shop", total, payees)
	}
	for name, want := range map[string]int64{"Revolut Pockets": 18201, "PayPal": 0} {
		if got := balanceOf(t, l, name); got != want {
			t.Errorf("%s = %d, want %d", name, got, want)
		}
	}
	if _, err := l.Account(context.Background(), CardTopUpAccount); err == nil {
		t.Error("the holding account was created though nothing waits in it")
	}

	again := mustImport(t, l, paypalSide())
	if len(again.New) != 0 || len(again.Paired) != 0 || again.Duplicates != 2 {
		t.Errorf("paypal again = %+v", again)
	}
}

func TestPayPalBeforeRevolutWaitsInTheHoldingAccountThenEndsTheSame(t *testing.T) {
	l := newLedgerWith(t, "AUD")
	first := mustImport(t, l, paypalSide())
	if len(first.Paired) != 0 || len(first.New) != 2 {
		t.Errorf("paypal first: %d paired, %d new; want 0 and 2", len(first.Paired), len(first.New))
	}
	// Until Revolut is in, the top-up waits: the holding account shows it.
	if got := balanceOf(t, l, CardTopUpAccount); got != -1799 {
		t.Errorf("holding account = %d, want -1799 waiting", got)
	}

	res := mustImport(t, l, revolutSide())
	if len(res.Paired) != 1 || len(res.New) != 0 {
		t.Errorf("revolut after: %d paired, %d new; want 1 and 0", len(res.Paired), len(res.New))
	}
	total, payees := spending(t, l)
	if total != -1799 || len(payees) != 1 || payees[0] != "Game Shop" {
		t.Errorf("spending = %d by %v, want 17.99 once, at Game Shop", total, payees)
	}
	for name, want := range map[string]int64{"Revolut Pockets": 18201, "PayPal": 0, CardTopUpAccount: 0} {
		if got := balanceOf(t, l, name); got != want {
			t.Errorf("%s = %d, want %d", name, got, want)
		}
	}

	again := mustImport(t, l, revolutSide())
	if len(again.New) != 0 || len(again.Paired) != 0 || again.Duplicates != 1 {
		t.Errorf("revolut again = %+v", again)
	}
}

func TestTwoEquallyGoodCardPaymentsLeaveTheTopUpUnpairedAndFlagged(t *testing.T) {
	l := newLedgerWith(t, "AUD")
	rev := revolutSide()
	twin := rev.Entries[0]
	twin.Fingerprints, twin.Payee, twin.Description = []string{"revolut:r2"}, "Apple", "Apple"
	rev.Entries = append(rev.Entries, twin)
	mustImport(t, l, rev)

	res := mustImport(t, l, paypalSide())
	if len(res.Paired) != 0 || len(res.Flagged) != 1 {
		t.Fatalf("paired %d, flagged %+v; want none paired and one flag", len(res.Paired), res.Flagged)
	}
	if got := balanceOf(t, l, CardTopUpAccount); got != -1799 {
		t.Errorf("holding account = %d, want the unpaired top-up showing", got)
	}
}

func TestATopUpPairsWithinADayEitherSideAndNoFurther(t *testing.T) {
	for _, c := range []struct {
		revolutDate string
		pairs       bool
	}{
		{"2026-11-02", true}, {"2026-11-04", true}, {"2026-11-01", false}, {"2026-11-05", false},
	} {
		l := newLedgerWith(t, "AUD")
		rev := revolutSide()
		rev.Entries[0].Date = c.revolutDate
		mustImport(t, l, rev)
		res := mustImport(t, l, paypalSide()) // the top-up is dated 2026-11-03
		if got := len(res.Paired) == 1; got != c.pairs {
			t.Errorf("card payment on %s: paired %v, want %v", c.revolutDate, got, c.pairs)
		}
	}
}
