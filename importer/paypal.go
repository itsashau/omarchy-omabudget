package importer

import (
	"fmt"
	"io"
	"time"

	"github.com/karamble/omarchy-omabudget/domain"
)

// paypalColumns are the ones the parser reads, by header name.
var paypalColumns = []string{"Date", "Description", "Currency", "Net", "Balance", "Transaction ID", "Name"}

const (
	paypalAccount   = "PayPal"
	payLaterAccount = "PayPal Pay Later"
)

// paypalPayments are the descriptions PayPal gives money paid out to a
// merchant: an expense, named after the merchant.
var paypalPayments = map[string]bool{
	"Pre-approved payment":     true,
	"General payment":          true,
	"Express Checkout payment": true,
}

// ParsePayPal reads a PayPal Australia activity download (CSV, all
// transactions).
//
// A purchase paid by card is two rows: the payment, and a "General card
// deposit" that funds it. The deposit becomes a transfer into PayPal from
// domain.CardTopUpAccount; the ledger re-points it to the card's own account
// once that card's export shows the matching payment.
func ParsePayPal(r io.Reader) (Plan, error) {
	rows, err := readTable(r, paypalColumns)
	if err != nil {
		return Plan{}, fmt.Errorf("paypal: %w", err)
	}
	p := Plan{Source: "paypal"}
	opened := map[string]bool{}
	open := func(a Account) {
		if !opened[a.Name] {
			opened[a.Name] = true
			p.Accounts = append(p.Accounts, a)
		}
	}

	for _, row := range rows {
		cur := row.get("Currency")
		if cur != "AUD" {
			p.Skipped = append(p.Skipped, Skip{Line: row.line, Reason: "in " + cur + "; only AUD is imported for now"})
			continue
		}
		net, err := minor(row.get("Net"), cur)
		if err != nil {
			return Plan{}, row.errorf("net: %w", err)
		}
		balance, err := minor(row.get("Balance"), cur)
		if err != nil {
			return Plan{}, row.errorf("balance: %w", err)
		}
		day, err := time.Parse("2/1/2006", row.get("Date"))
		if err != nil {
			return Plan{}, row.errorf("date %q: want day/month/year", row.get("Date"))
		}
		date := day.Format("2006-01-02")

		// The wallet opens from the balance before the file's first row.
		open(Account{Name: paypalAccount, Type: domain.Checking, Currency: cur,
			OpeningBalance: balance - net, OpeningDate: date})

		desc := row.get("Description")
		fp := []string{"paypal:" + row.get("Transaction ID")}
		switch {
		case desc == "General card deposit":
			open(Account{Name: domain.CardTopUpAccount, Type: domain.Checking, Currency: cur, OpeningDate: date})
			p.Entries = append(p.Entries, Entry{
				Fingerprints: fp, Kind: domain.Transfer, Date: date,
				Account: domain.CardTopUpAccount, CounterAccount: paypalAccount, Amount: -net,
				Match: domain.MatchCardTopUp,
			})
		case desc == "PayPal Buyer Credit payment funding":
			// Pay in 4: borrowed, so it comes from a loan that shows as owed.
			open(Account{Name: payLaterAccount, Type: domain.Loan, Currency: cur, OpeningDate: date})
			p.Entries = append(p.Entries, Entry{
				Fingerprints: fp, Kind: domain.Transfer, Date: date,
				Account: payLaterAccount, CounterAccount: paypalAccount, Amount: -net,
			})
		case paypalPayments[desc]:
			p.Entries = append(p.Entries, Entry{
				Fingerprints: fp, Kind: domain.Expense, Date: date, Account: paypalAccount,
				Amount: net, Payee: row.get("Name"), Description: desc,
			})
		default:
			// Booked by its sign so the wallet's balance stays right, and
			// flagged so it gets a look; a type seen for real gets its own case.
			kind := domain.Expense
			if net > 0 {
				kind = domain.Income
			}
			payee := row.get("Name")
			if payee == "" {
				payee = desc
			}
			p.Entries = append(p.Entries, Entry{
				Fingerprints: fp, Kind: kind, Date: date, Account: paypalAccount,
				Amount: net, Payee: payee, Description: desc,
				Notes: "PayPal row type '" + desc + "' not recognised",
			})
			p.Flagged = append(p.Flagged, Skip{Line: row.line, Reason: "PayPal row type '" + desc + "' not recognised: check it"})
		}
	}
	openOnEarliestDate(&p)
	return p, nil
}
