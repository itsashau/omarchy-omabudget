package importer

import (
	"strings"
	"testing"

	"github.com/karamble/omarchy-omabudget/domain"
)

// The fixtures below are made up. They copy the header and the kinds of rows
// a real Revolut Australia statement export has, never real figures.
const revolutHeader = "Type,Product,Started Date,Completed Date,Description,Amount,Fee,Currency,State,Balance\n"

func parseRevolut(t *testing.T, rows string) Plan {
	t.Helper()
	p, err := ParseRevolut(strings.NewReader(revolutHeader + rows))
	if err != nil {
		t.Fatalf("ParseRevolut: %v", err)
	}
	return p
}

func TestCardPaymentBecomesAnExpenseOnTheCurrentAccount(t *testing.T) {
	p := parseRevolut(t,
		"Card Payment,Current,2026-10-30 09:15:00,2026-11-01 10:00:00,Bakery Lane,-12.50,0.00,AUD,COMPLETED,487.50\n")

	if len(p.Accounts) != 1 {
		t.Fatalf("want 1 account, got %+v", p.Accounts)
	}
	a := p.Accounts[0]
	if a.Name != "Revolut" || a.Type != domain.Checking || a.Currency != "AUD" {
		t.Errorf("account = %+v, want Revolut / checking / AUD", a)
	}
	// 487.50 after a 12.50 payment means 500.00 before it.
	if a.OpeningBalance != 50000 || a.OpeningDate != "2026-10-30" {
		t.Errorf("opening = %d on %s, want 50000 on 2026-10-30", a.OpeningBalance, a.OpeningDate)
	}

	if len(p.Entries) != 1 {
		t.Fatalf("want 1 entry, got %+v", p.Entries)
	}
	e := p.Entries[0]
	if e.Kind != domain.Expense || e.Date != "2026-10-30" || e.Account != "Revolut" ||
		e.Amount != -1250 || e.Payee != "Bakery Lane" {
		t.Errorf("entry = %+v", e)
	}
}

func TestEachProductIsItsOwnAccountWithItsOwnOpeningBalance(t *testing.T) {
	p := parseRevolut(t, ""+
		"Card Payment,Current,2026-11-02 08:00:00,2026-11-02 09:00:00,Corner Store,-5.00,0.00,AUD,COMPLETED,95.00\n"+
		"Card Payment,Savings,2026-11-03 08:00:00,2026-11-03 09:00:00,Phone Co,-30.00,0.00,AUD,COMPLETED,170.00\n"+
		"Interest,Deposit,2026-11-04 08:00:00,2026-11-04 09:00:00,\"Net interest paid to \"\"Instant Access Savings\"\" for Nov 4, 2026\",0.42,0.00,AUD,COMPLETED,1000.42\n"+
		"Card Payment,Current,2026-11-05 08:00:00,2026-11-05 09:00:00,Corner Store,-10.00,0.00,AUD,COMPLETED,85.00\n")

	want := []Account{
		{Name: "Revolut", Type: domain.Checking, Currency: "AUD", OpeningBalance: 10000, OpeningDate: "2026-11-02"},
		{Name: "Revolut Pockets", Type: domain.Savings, Currency: "AUD", OpeningBalance: 20000, OpeningDate: "2026-11-03"},
		{Name: "Revolut Instant Access Savings", Type: domain.Savings, Currency: "AUD", OpeningBalance: 100000, OpeningDate: "2026-11-04"},
	}
	if len(p.Accounts) != len(want) {
		t.Fatalf("accounts = %+v", p.Accounts)
	}
	for i := range want {
		if p.Accounts[i] != want[i] {
			t.Errorf("account %d = %+v, want %+v", i, p.Accounts[i], want[i])
		}
	}
	for i, acct := range []string{"Revolut", "Revolut Pockets", "Revolut Instant Access Savings", "Revolut"} {
		if p.Entries[i].Account != acct {
			t.Errorf("entry %d on %q, want %q", i, p.Entries[i].Account, acct)
		}
	}
}

func TestMovesBetweenOwnBalancesPairIntoOneTransfer(t *testing.T) {
	p := parseRevolut(t, ""+
		"Transfer,Current,2026-11-06 07:00:00,2026-11-06 07:00:01,To pocket AUD Phone/Internet from AUD,-50.00,0.00,AUD,COMPLETED,450.00\n"+
		"Transfer,Savings,2026-11-06 07:00:00,2026-11-06 07:00:01,To pocket AUD Phone/Internet from AUD,50.00,0.00,AUD,COMPLETED,250.00\n"+
		"Transfer,Current,2026-11-07 07:00:00,2026-11-07 07:00:01,From Instant Access Savings,20.00,0.00,AUD,COMPLETED,470.00\n"+
		"Transfer,Deposit,2026-11-07 07:00:00,2026-11-07 07:00:01,From Instant Access Savings,-20.00,0.00,AUD,COMPLETED,980.00\n")

	if len(p.Entries) != 2 {
		t.Fatalf("want 2 transfers, got %+v", p.Entries)
	}
	want := []Entry{
		{Kind: domain.Transfer, Date: "2026-11-06", Account: "Revolut", CounterAccount: "Revolut Pockets", Amount: -5000},
		{Kind: domain.Transfer, Date: "2026-11-07", Account: "Revolut Instant Access Savings", CounterAccount: "Revolut", Amount: -2000},
	}
	for i, w := range want {
		e := p.Entries[i]
		if e.Kind != w.Kind || e.Date != w.Date || e.Account != w.Account ||
			e.CounterAccount != w.CounterAccount || e.Amount != w.Amount || e.Payee != "" {
			t.Errorf("entry %d = %+v, want %+v", i, e, w)
		}
		if len(e.Fingerprints) != 2 || e.Fingerprints[0] == e.Fingerprints[1] {
			t.Errorf("entry %d fingerprints = %v, want one per row", i, e.Fingerprints)
		}
	}
	// Both sides still say where each balance started.
	if len(p.Accounts) != 3 {
		t.Errorf("accounts = %+v", p.Accounts)
	}
}

func TestTheSameRowAlwaysHasTheSameFingerprint(t *testing.T) {
	row := "Card Payment,Current,2026-11-02 08:00:00,2026-11-02 09:00:00,Corner Store,-5.00,0.00,AUD,COMPLETED,95.00\n"
	other := "Card Payment,Current,2026-11-02 08:00:00,2026-11-02 09:00:00,Corner Store,-5.00,0.00,AUD,COMPLETED,90.00\n"
	a := parseRevolut(t, row).Entries[0].Fingerprints
	b := parseRevolut(t, "Card Payment,Current,2026-11-01 08:00:00,2026-11-01 09:00:00,Earlier,-1.00,0.00,AUD,COMPLETED,100.00\n"+row).Entries[1].Fingerprints
	if len(a) != 1 || len(b) != 1 || a[0] != b[0] {
		t.Errorf("same row in two exports: %v vs %v", a, b)
	}
	// Two identical purchases a moment apart differ in the balance after them.
	c := parseRevolut(t, row+other).Entries
	if c[0].Fingerprints[0] == c[1].Fingerprints[0] {
		t.Error("two different rows share a fingerprint")
	}
}

func TestExchangeRoundUpsAreTransfersIntoTheBitcoinAccount(t *testing.T) {
	p := parseRevolut(t, ""+
		"Card Payment,Current,2026-11-24 06:00:00,2026-11-24 06:00:01,Corner Store,-4.20,0.00,AUD,COMPLETED,95.80\n"+
		"Exchange,Current,2026-11-24 06:00:05,2026-11-24 06:00:06,Transfer to Revolut Bank Australia Pty Ltd,-0.80,0.00,AUD,COMPLETED,95.00\n")

	if len(p.Accounts) != 2 {
		t.Fatalf("accounts = %+v", p.Accounts)
	}
	btc := p.Accounts[1]
	if btc != (Account{Name: "Revolut Bitcoin", Type: domain.Investment, Currency: "AUD", OpeningBalance: 0, OpeningDate: "2026-11-24"}) {
		t.Errorf("bitcoin account = %+v", btc)
	}
	e := p.Entries[1]
	if e.Kind != domain.Transfer || e.Account != "Revolut" || e.CounterAccount != "Revolut Bitcoin" ||
		e.Amount != -80 || len(e.Fingerprints) != 1 {
		t.Errorf("round-up = %+v", e)
	}
}

func TestFeesAreTakenFromTheAmountAndNoted(t *testing.T) {
	p := parseRevolut(t, ""+
		"Transfer,Current,2026-11-08 10:00:00,2026-11-08 10:00:01,Revpoints Spare change,-0.69,0.07,AUD,COMPLETED,99.24\n"+
		"Interest,Deposit,2026-11-09 00:00:00,2026-11-09 00:00:01,\"Net interest paid to \"\"Instant Access Savings\"\" for Nov 9, 2026\",0.50,0.05,AUD,COMPLETED,1000.45\n"+
		"Card Payment,Current,2026-11-10 10:00:00,2026-11-10 10:00:01,Corner Store,-4.24,0.00,AUD,COMPLETED,95.00\n")

	spare, interest, card := p.Entries[0], p.Entries[1], p.Entries[2]
	if spare.Amount != -76 || spare.Notes != "incl. 0.07 fee" {
		t.Errorf("spare change = %d %q, want -76 with the fee noted", spare.Amount, spare.Notes)
	}
	if interest.Kind != domain.Income || interest.Amount != 45 || interest.Notes != "incl. 0.05 fee" {
		t.Errorf("interest = %+v, want income of 45 with the fee noted", interest)
	}
	if card.Notes != "" {
		t.Errorf("a row with no fee has notes %q", card.Notes)
	}
}

func TestCategoriesArePresetOnlyWhereTheRowSaysWhatItIs(t *testing.T) {
	p := parseRevolut(t, ""+
		"Interest,Deposit,2026-11-09 00:00:00,2026-11-09 00:00:01,\"Net interest paid to \"\"Instant Access Savings\"\" for Nov 9, 2026\",0.50,0.00,AUD,COMPLETED,1000.50\n"+
		"Transfer,Current,2026-11-10 10:00:00,2026-11-10 10:00:01,Revpoints Spare change,-0.69,0.07,AUD,COMPLETED,99.24\n"+
		"Deposit,Current,2026-11-11 10:00:00,2026-11-11 10:00:01,Payment from Example Employer,1500.00,0.00,AUD,COMPLETED,1599.24\n"+
		"Card Payment,Current,2026-11-12 10:00:00,2026-11-12 10:00:01,Corner Store,-4.24,0.00,AUD,COMPLETED,1595.00\n")

	// Daily interest rows each name their date, so the bank is the payee and
	// the wording is kept as the description.
	if e := p.Entries[0]; e.Payee != "Revolut" || e.Description != `Net interest paid to "Instant Access Savings" for Nov 9, 2026` {
		t.Errorf("interest payee %q, description %q", e.Payee, e.Description)
	}

	want := []string{"Investment income / Interest", "Financial / Bank fees & commissions", "", ""}
	for i, w := range want {
		if p.Entries[i].Category != w {
			t.Errorf("entry %d (%s) category = %q, want %q", i, p.Entries[i].Payee, p.Entries[i].Category, w)
		}
	}
}

func TestRowsThatChangeNothingOrCannotBeReadYetAreSkippedWithAReason(t *testing.T) {
	p := parseRevolut(t, ""+
		"Card Payment,Current,2026-11-13 10:00:00,,Corner Store,-4.00,0.00,AUD,PENDING,\n"+
		"Card Payment,Current,2026-11-13 11:00:00,,Corner Store,-9.00,0.00,AUD,DECLINED,96.00\n"+
		"Card Payment,Current,2026-11-13 12:00:00,2026-11-13 12:00:01,Overseas Shop,-10.00,0.00,USD,COMPLETED,40.00\n"+
		"Transfer,Savings,2026-11-14 09:00:00,2026-11-14 09:00:01,Pocket Withdrawal,-25.00,0.00,AUD,COMPLETED,175.00\n"+
		"Transfer,Savings,2026-11-14 09:00:00,2026-11-14 09:00:01,To pocket AUD Vehicle from AUD,25.00,0.00,AUD,COMPLETED,200.00\n"+
		"Card Payment,Current,2026-11-15 10:00:00,2026-11-15 10:00:01,Corner Store,-6.00,0.00,AUD,COMPLETED,90.00\n")

	want := []Skip{
		{Line: 2, Reason: "pending, not completed yet"},
		{Line: 3, Reason: "declined, not completed"},
		{Line: 4, Reason: "in USD; only AUD is imported for now"},
		{Line: 5, Reason: "a move between pockets, which changes no balance"},
		{Line: 6, Reason: "a move between pockets, which changes no balance"},
	}
	if len(p.Skipped) != len(want) {
		t.Fatalf("skipped = %+v", p.Skipped)
	}
	for i := range want {
		if p.Skipped[i] != want[i] {
			t.Errorf("skip %d = %+v, want %+v", i, p.Skipped[i], want[i])
		}
	}
	if len(p.Entries) != 1 || p.Entries[0].Amount != -600 {
		t.Errorf("entries = %+v, want only the completed AUD purchase", p.Entries)
	}
	// No account is opened for skipped rows alone, and skipped rows don't
	// shift the opening balance of the account that is opened.
	if len(p.Accounts) != 1 || p.Accounts[0].Name != "Revolut" || p.Accounts[0].OpeningBalance != 9600 {
		t.Errorf("accounts = %+v", p.Accounts)
	}
}

func TestAnAccountOpensOnItsEarliestDateEvenWhenRowsSettleOutOfOrder(t *testing.T) {
	// Listed by when they settled; the second was tapped two days earlier.
	p := parseRevolut(t, ""+
		"Card Payment,Current,2026-11-01 09:00:00,2026-11-01 09:00:01,Corner Store,-5.00,0.00,AUD,COMPLETED,95.00\n"+
		"Card Payment,Current,2026-10-30 18:00:00,2026-11-01 10:00:00,Late Settler,-15.00,0.00,AUD,COMPLETED,80.00\n")

	a := p.Accounts[0]
	if a.OpeningDate != "2026-10-30" || a.OpeningBalance != 10000 {
		t.Errorf("opening = %d on %s, want 10000 on 2026-10-30", a.OpeningBalance, a.OpeningDate)
	}
}

func TestOpeningBalancesHoldWhenTheExportIsGroupedByProduct(t *testing.T) {
	// Real exports list every pocket row, then every Current row: the pocket
	// top-up's Current leg is not Current's first row.
	p := parseRevolut(t, ""+
		"Transfer,Savings,2026-11-05 07:00:00,2026-11-05 07:00:01,To pocket AUD Bills from AUD,40.00,0.00,AUD,COMPLETED,140.00\n"+
		"Card Payment,Current,2026-11-02 08:00:00,2026-11-02 09:00:00,Corner Store,-10.00,0.00,AUD,COMPLETED,490.00\n"+
		"Transfer,Current,2026-11-05 07:00:00,2026-11-05 07:00:01,To pocket AUD Bills from AUD,-40.00,0.00,AUD,COMPLETED,450.00\n")

	got := map[string]int64{}
	for _, a := range p.Accounts {
		got[a.Name] = a.OpeningBalance
	}
	if got["Revolut"] != 50000 || got["Revolut Pockets"] != 10000 {
		t.Errorf("openings = %v, want Revolut 50000 and Pockets 10000", got)
	}
}

func TestOnlyCardPaymentsMayPairWithAWalletTopUp(t *testing.T) {
	p := parseRevolut(t, ""+
		"Card Payment,Savings,2026-11-03 15:00:10,2026-11-03 15:00:11,Steam,-17.99,0.00,AUD,COMPLETED,182.01\n"+
		"Transfer,Current,2026-11-04 09:00:00,2026-11-04 09:00:01,Energy Co,-17.99,0.00,AUD,COMPLETED,482.01\n"+
		"Transfer,Current,2026-11-05 10:00:00,2026-11-05 10:00:01,Revpoints Spare change,-0.50,0.05,AUD,COMPLETED,481.46\n")

	for i, want := range []string{domain.MatchCardPayment, "", ""} {
		if p.Entries[i].Match != want {
			t.Errorf("%s match = %q, want %q", p.Entries[i].Payee, p.Entries[i].Match, want)
		}
	}
}
