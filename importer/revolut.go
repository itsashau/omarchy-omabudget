package importer

import (
	"bufio"
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"strings"

	"github.com/karamble/omarchy-omabudget/domain"
	"github.com/karamble/omarchy-omabudget/money"
)

// revolutColumns are the ones the parser reads, by header name, so a column
// Revolut adds or moves does not shift the others.
var revolutColumns = []string{"Type", "Product", "Started Date", "Description", "Amount", "Fee", "Currency", "State", "Balance"}

// revolutProducts maps the export's Product column to the account it is.
// Each product keeps its own running balance in the export. "Savings" is
// every pocket together: the export never says which pocket a row touched.
var revolutProducts = map[string]struct {
	name string
	kind domain.AccountType
}{
	"Current": {"Revolut", domain.Checking},
	"Savings": {"Revolut Pockets", domain.Savings},
	"Deposit": {"Revolut Instant Access Savings", domain.Savings},
}

const bitcoinAccount = "Revolut Bitcoin"

// ParseRevolut reads a Revolut Australia account statement exported as CSV.
func ParseRevolut(r io.Reader) (Plan, error) {
	rows, err := readTable(r, revolutColumns)
	if err != nil {
		return Plan{}, fmt.Errorf("revolut: %w", err)
	}
	p := Plan{Source: "revolut"}

	var parsed []revolutRow
	for _, row := range rows {
		if state := row.get("State"); state != "COMPLETED" {
			reason := strings.ToLower(state) + ", not completed"
			if state == "PENDING" {
				reason += " yet"
			}
			p.Skipped = append(p.Skipped, Skip{Line: row.line, Reason: reason})
			continue
		}
		if cur := row.get("Currency"); cur != "AUD" {
			p.Skipped = append(p.Skipped, Skip{Line: row.line, Reason: "in " + cur + "; only AUD is imported for now"})
			continue
		}
		r, err := readRevolutRow(row)
		if err != nil {
			return Plan{}, err
		}
		parsed = append(parsed, r)
	}

	// Each account opens from the balance before its first row in the file.
	// That is not always the row that first lands on it: exports group rows
	// by product, so a pocket top-up's Current leg can come long before
	// Current's own first row is reached.
	first := map[string]revolutRow{}
	for _, r := range parsed {
		if _, ok := first[r.account]; !ok {
			first[r.account] = r
		}
	}
	opened := map[string]bool{}
	open := func(a Account) {
		if !opened[a.Name] {
			opened[a.Name] = true
			p.Accounts = append(p.Accounts, a)
		}
	}
	openFor := func(r revolutRow) {
		f := first[r.account]
		open(Account{Name: f.account, Type: f.accountType, Currency: f.currency,
			OpeningBalance: f.balance - f.net, OpeningDate: f.date})
	}

	partner := pairOwnMoves(parsed)
	for i, r := range parsed {
		j, paired := partner[i]
		switch {
		case paired && parsed[j].account == r.account:
			// Pocket to pocket: both legs are inside "Revolut Pockets".
			p.Skipped = append(p.Skipped, Skip{Line: r.line, Reason: "a move between pockets, which changes no balance"})
		case paired && j < i:
			// Emitted with its first leg.
		case paired:
			from, to := r, parsed[j]
			if from.net > 0 {
				from, to = to, from
			}
			openFor(r)
			openFor(parsed[j])
			p.Entries = append(p.Entries, Entry{
				Fingerprints: []string{r.fingerprint, parsed[j].fingerprint},
				Kind:         domain.Transfer, Date: from.date,
				Account: from.account, CounterAccount: to.account, Amount: from.net,
			})
		case r.typ == "Exchange":
			// Round-ups that buy bitcoin. The export only has the dollars, so
			// the bitcoin account holds what has been put in, in AUD.
			openFor(r)
			open(Account{Name: bitcoinAccount, Type: domain.Investment, Currency: r.currency, OpeningDate: r.date})
			p.Entries = append(p.Entries, Entry{
				Fingerprints: []string{r.fingerprint},
				Kind:         domain.Transfer, Date: r.date,
				Account: r.account, CounterAccount: bitcoinAccount, Amount: r.net,
			})
		default:
			openFor(r)
			kind := domain.Expense
			if r.net > 0 {
				kind = domain.Income
			}
			e := Entry{
				Fingerprints: []string{r.fingerprint},
				Kind:         kind, Date: r.date, Account: r.account, Amount: r.net,
				Payee: r.description, Description: r.description, Notes: r.feeNote,
			}
			switch {
			case r.typ == "Card Payment":
				// May be a wallet top-up (PayPal) that the wallet's own
				// export names the real merchant for.
				e.Match = domain.MatchCardPayment
			case r.typ == "Interest":
				// Each day's row names its date; one payee for all of them.
				e.Payee = "Revolut"
				e.Category = "Investment income / Interest"
			case r.description == "Revpoints Spare change":
				// Round-ups that bought RevPoints, until November 2026.
				e.Category = "Financial / Bank fees & commissions"
			}
			p.Entries = append(p.Entries, e)
		}
	}
	openOnEarliestDate(&p)
	return p, nil
}

// openOnEarliestDate moves each account's opening date back to its earliest
// entry. Exports list rows by when they settled, and a row can settle days
// after a later one was made.
func openOnEarliestDate(p *Plan) {
	earliest := map[string]string{}
	note := func(account, date string) {
		if d, ok := earliest[account]; !ok || date < d {
			earliest[account] = date
		}
	}
	for _, e := range p.Entries {
		note(e.Account, e.Date)
		if e.CounterAccount != "" {
			note(e.CounterAccount, e.Date)
		}
	}
	for i, a := range p.Accounts {
		if d, ok := earliest[a.Name]; ok {
			p.Accounts[i].OpeningDate = d
		}
	}
}

// revolutRow is one export row, read and checked.
type revolutRow struct {
	line        int
	typ         string
	account     string
	accountType domain.AccountType
	started     string // the full timestamp, which both legs of a move share
	date        string
	description string
	currency    string
	net         int64 // Amount less Fee: what the balance actually moved by
	feeNote     string
	balance     int64
	fingerprint string
}

func readRevolutRow(row tableRow) (revolutRow, error) {
	cur := row.get("Currency")
	amount, err := minor(row.get("Amount"), cur)
	if err != nil {
		return revolutRow{}, row.errorf("amount: %w", err)
	}
	fee, err := minor(row.get("Fee"), cur)
	if err != nil {
		return revolutRow{}, row.errorf("fee: %w", err)
	}
	balance, err := minor(row.get("Balance"), cur)
	if err != nil {
		return revolutRow{}, row.errorf("balance: %w", err)
	}
	product, ok := revolutProducts[row.get("Product")]
	if !ok {
		return revolutRow{}, row.errorf("unknown product %q", row.get("Product"))
	}
	feeNote := ""
	if fee != 0 {
		feeNote = "incl. " + row.get("Fee") + " fee"
	}
	return revolutRow{
		line:        row.line,
		feeNote:     feeNote,
		typ:         row.get("Type"),
		account:     product.name,
		accountType: product.kind,
		started:     row.get("Started Date"),
		date:        datePart(row.get("Started Date")),
		description: row.get("Description"),
		currency:    cur,
		net:         amount - fee,
		balance:     balance,
		// The balance after the row tells two identical purchases apart, and
		// it is the same in every export that includes the row.
		fingerprint: fingerprint("revolut", row.get("Product"), row.get("Started Date"),
			row.get("Description"), row.get("Amount"), row.get("Fee"), row.get("Balance")),
	}, nil
}

// ownMovePrefixes start the descriptions Revolut gives money moved between
// the customer's own balances: pockets and Instant Access Savings.
var ownMovePrefixes = []string{"To pocket ", "Pocket Withdrawal", "To Instant Access Savings", "From Instant Access Savings"}

func isOwnMove(r revolutRow) bool {
	if r.typ != "Transfer" {
		return false
	}
	for _, prefix := range ownMovePrefixes {
		if strings.HasPrefix(r.description, prefix) {
			return true
		}
	}
	return false
}

// pairOwnMoves finds the two legs of each move between own balances: the
// same moment, the same money, opposite signs. Both legs can be on the same
// account, when money moves from one pocket to another. It returns each
// paired row's partner by index.
func pairOwnMoves(rows []revolutRow) map[int]int {
	partner := map[int]int{}
	for i := range rows {
		if _, done := partner[i]; done || !isOwnMove(rows[i]) {
			continue
		}
		for j := i + 1; j < len(rows); j++ {
			if _, done := partner[j]; done || !isOwnMove(rows[j]) {
				continue
			}
			if rows[j].started == rows[i].started && rows[j].net == -rows[i].net {
				partner[i], partner[j] = j, i
				break
			}
		}
	}
	return partner
}

// table is a CSV read by header name.
type tableRow struct {
	line   int
	fields []string
	index  map[string]int
}

func (r tableRow) get(col string) string { return strings.TrimSpace(r.fields[r.index[col]]) }

func (r tableRow) errorf(format string, args ...any) error {
	return fmt.Errorf("line %d: "+format, append([]any{r.line}, args...)...)
}

// readTable reads a CSV whose first line names the columns, and checks the
// ones wanted are there.
func readTable(r io.Reader, want []string) ([]tableRow, error) {
	// A byte order mark before the header (PayPal writes one) would sit in
	// front of the first quote, which the CSV reader refuses; drop it first.
	br := bufio.NewReader(r)
	if bom, err := br.Peek(3); err == nil && string(bom) == "\ufeff" {
		br.Discard(3)
	}
	cr := csv.NewReader(br)
	cr.FieldsPerRecord = -1
	header, err := cr.Read()
	if err != nil {
		return nil, fmt.Errorf("reading the header: %w", err)
	}
	index := map[string]int{}
	for i, h := range header {
		index[strings.TrimSpace(h)] = i
	}
	var missing []string
	for _, c := range want {
		if _, ok := index[c]; !ok {
			missing = append(missing, c)
		}
	}
	if len(missing) > 0 {
		return nil, fmt.Errorf("not the expected export: missing column(s) %s", strings.Join(missing, ", "))
	}
	var rows []tableRow
	for line := 2; ; line++ {
		fields, err := cr.Read()
		if errors.Is(err, io.EOF) {
			return rows, nil
		}
		if err != nil {
			return nil, err
		}
		if len(fields) < len(header) {
			return nil, fmt.Errorf("line %d: %d fields, the header has %d", line, len(fields), len(header))
		}
		rows = append(rows, tableRow{line: line, fields: fields, index: index})
	}
}

// minor parses a bank's decimal figure into minor units. Zero is a figure
// banks print (a fee of 0.00), not a mistake, so it is allowed here.
func minor(text, currency string) (int64, error) {
	a, err := money.Parse(text, currency)
	if errors.Is(err, money.ErrZero) {
		return 0, nil
	}
	if err != nil {
		return 0, err
	}
	return a.Minor, nil
}

// datePart keeps the day of a "2006-01-02 15:04:05" timestamp.
func datePart(ts string) string {
	day, _, _ := strings.Cut(ts, " ")
	return day
}
