package importer

import (
	"strings"
	"testing"

	"github.com/karamble/omarchy-omabudget/domain"
)

// Made up, with the byte order mark, the quoting and the header a real
// PayPal Australia activity download has.
const paypalHeader = "\ufeff\"Date\",\"Time\",\"Time Zone\",\"Description\",\"Currency\",\"Gross\",\"Fee\",\"Net\",\"Balance\",\"Transaction ID\",\"From email\",\"Name\",\"Bank Name\",\"Bank Account\",\"Shipping and handling amount\",\"GST\",\"Invoice ID\",\"Reference Txn ID\"\n"

// paypalRow writes one row; the columns the parser ignores are left blank.
func paypalRow(date, time, desc, gross, balance, id, name, ref string) string {
	q := func(s string) string { return `"` + s + `"` }
	return strings.Join([]string{q(date), q(time), q("Australia/Brisbane"), q(desc), q("AUD"),
		q(gross), q("0.00"), q(gross), q(balance), q(id), q(""), q(name), q(""), q(""), q("0.00"), q(""), q(""), q(ref)}, ",") + "\n"
}

func parsePayPal(t *testing.T, rows string) Plan {
	t.Helper()
	p, err := ParsePayPal(strings.NewReader(paypalHeader + rows))
	if err != nil {
		t.Fatalf("ParsePayPal: %v", err)
	}
	return p
}

func TestACardFundedPaymentIsAnExpensePlusATopUpToMatch(t *testing.T) {
	p := parsePayPal(t, ""+
		paypalRow("3/11/2026", "15:00:13", "Pre-approved payment", "-17.99", "-17.99", "PAY1", "Game Shop", "")+
		paypalRow("3/11/2026", "15:00:13", "General card deposit", "17.99", "0.00", "DEP1", "", "PAY1"))

	if len(p.Accounts) != 2 {
		t.Fatalf("accounts = %+v", p.Accounts)
	}
	if a := p.Accounts[0]; a != (Account{Name: "PayPal", Type: domain.Checking, Currency: "AUD", OpeningBalance: 0, OpeningDate: "2026-11-03"}) {
		t.Errorf("paypal account = %+v", a)
	}
	if a := p.Accounts[1]; a != (Account{Name: domain.CardTopUpAccount, Type: domain.Checking, Currency: "AUD", OpeningBalance: 0, OpeningDate: "2026-11-03"}) {
		t.Errorf("holding account = %+v", a)
	}

	if len(p.Entries) != 2 {
		t.Fatalf("entries = %+v", p.Entries)
	}
	pay, dep := p.Entries[0], p.Entries[1]
	if pay.Kind != domain.Expense || pay.Date != "2026-11-03" || pay.Account != "PayPal" || pay.Amount != -1799 ||
		pay.Payee != "Game Shop" || pay.Description != "Pre-approved payment" ||
		len(pay.Fingerprints) != 1 || pay.Fingerprints[0] != "paypal:PAY1" {
		t.Errorf("payment = %+v", pay)
	}
	if dep.Kind != domain.Transfer || dep.Account != domain.CardTopUpAccount || dep.CounterAccount != "PayPal" ||
		dep.Amount != -1799 || dep.Match != domain.MatchCardTopUp || dep.Fingerprints[0] != "paypal:DEP1" {
		t.Errorf("top-up = %+v", dep)
	}
}

func TestBuyerCreditFundsAPaymentFromThePayLaterLoan(t *testing.T) {
	p := parsePayPal(t, ""+
		paypalRow("8/11/2026", "10:00:00", "Express Checkout payment", "-120.00", "-120.00", "PAY2", "Shoe Shop", "")+
		paypalRow("8/11/2026", "10:00:00", "PayPal Buyer Credit payment funding", "120.00", "0.00", "BC1", "", "PAY2"))

	var loan *Account
	for i := range p.Accounts {
		if p.Accounts[i].Name == "PayPal Pay Later" {
			loan = &p.Accounts[i]
		}
	}
	if loan == nil || loan.Type != domain.Loan || loan.OpeningBalance != 0 {
		t.Fatalf("accounts = %+v, want a PayPal Pay Later loan from zero", p.Accounts)
	}
	e := p.Entries[1]
	if e.Kind != domain.Transfer || e.Account != "PayPal Pay Later" || e.CounterAccount != "PayPal" ||
		e.Amount != -12000 || e.Match != "" {
		t.Errorf("buyer credit = %+v", e)
	}
}

func TestRowTypesNotKnownYetAreImportedBySignAndFlagged(t *testing.T) {
	p := parsePayPal(t, ""+
		paypalRow("9/11/2026", "09:00:00", "Payment Refund", "25.00", "25.00", "REF1", "Shoe Shop", "PAY9")+
		paypalRow("9/11/2026", "09:05:00", "General Card Withdrawal", "-25.00", "0.00", "WD1", "", ""))

	refund, withdrawal := p.Entries[0], p.Entries[1]
	if refund.Kind != domain.Income || refund.Amount != 2500 || refund.Payee != "Shoe Shop" ||
		refund.Notes != "PayPal row type 'Payment Refund' not recognised" {
		t.Errorf("refund = %+v", refund)
	}
	// No name on the row: the description stands in, so it is not blank.
	if withdrawal.Kind != domain.Expense || withdrawal.Amount != -2500 || withdrawal.Payee != "General Card Withdrawal" {
		t.Errorf("withdrawal = %+v", withdrawal)
	}
	want := []Skip{
		{Line: 2, Reason: "PayPal row type 'Payment Refund' not recognised: check it"},
		{Line: 3, Reason: "PayPal row type 'General Card Withdrawal' not recognised: check it"},
	}
	if len(p.Flagged) != 2 || p.Flagged[0] != want[0] || p.Flagged[1] != want[1] {
		t.Errorf("flagged = %+v", p.Flagged)
	}
}

func TestPayPalRowsNotInAUDAreSkipped(t *testing.T) {
	usd := strings.Replace(paypalRow("9/11/2026", "09:00:00", "General payment", "-10.00", "-10.00", "PAY3", "US Shop", ""),
		`"AUD"`, `"USD"`, 1)
	p := parsePayPal(t, usd)
	if len(p.Entries) != 0 || len(p.Skipped) != 1 || p.Skipped[0] != (Skip{Line: 2, Reason: "in USD; only AUD is imported for now"}) {
		t.Errorf("entries %+v, skipped %+v", p.Entries, p.Skipped)
	}
}
