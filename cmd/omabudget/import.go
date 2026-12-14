package main

import (
	"bufio"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"text/tabwriter"

	"github.com/karamble/omarchy-omabudget/client"
	"github.com/karamble/omarchy-omabudget/domain"
	"github.com/karamble/omarchy-omabudget/money"
)

// previewRows is how many new transactions the preview lists before it
// summarises the rest; -json prints every one.
const previewRows = 15

// runImport reads a bank's CSV export into the ledger:
//
//	omabudget import ~/Downloads/account-statement.csv
//	omabudget import paypal ~/Downloads/PAYPALID-CSR-....CSV -dry-run
//
// The bank is told from the file's header; naming it insists on that one.
//
// It shows what the file would add and asks before writing anything. Rows
// already imported from an earlier export are recognised and left alone, and
// a PayPal top-up from a card is paired with that card's payment, whichever
// file comes first.
func runImport(args []string) error {
	fs := flag.NewFlagSet("import", flag.ExitOnError)
	c := bind(fs)
	dryRun := fs.Bool("dry-run", false, "show what would be imported, then stop")
	yes := fs.Bool("yes", false, "import without asking")
	positional, err := parseMixed(fs, args)
	if err != nil {
		return err
	}
	var source, file string
	switch len(positional) {
	case 1:
		file = positional[0]
	case 2:
		source, file = positional[0], positional[1]
	default:
		return fmt.Errorf("usage: omabudget import [revolut|paypal] FILE [-dry-run] [-yes]")
	}
	// The daemon resolves a relative path against the home directory; the
	// person typing means the directory they are in. A leading ~ is the
	// home directory even with no shell to expand it, as from the app.
	if home, err := os.UserHomeDir(); err == nil && (file == "~" || strings.HasPrefix(file, "~/")) {
		file = filepath.Join(home, strings.TrimPrefix(file, "~"))
	}
	path, err := filepath.Abs(file)
	if err != nil {
		return err
	}

	cl, err := c.dial()
	if err != nil {
		return err
	}
	send := func(commit bool) (domain.ImportResult, error) {
		ctx, cancel := timeout()
		defer cancel()
		var res domain.ImportResult
		err := cl.Do(ctx, "POST", "/api/import",
			map[string]any{"source": source, "path": path, "commit": commit}, &res)
		return res, err
	}

	preview, err := send(false)
	if err != nil {
		return err
	}
	changes := len(preview.New) + len(preview.Paired)
	if c.json && (*dryRun || changes == 0) {
		return client.PrintJSON(preview)
	}
	if !c.json {
		printImport(filepath.Base(path), preview)
	}
	if *dryRun {
		return nil
	}
	if changes == 0 {
		if !c.json {
			fmt.Println("Nothing new to import.")
		}
		return nil
	}
	if !*yes {
		question := fmt.Sprintf("Import %d transaction(s)", len(preview.New))
		if n := len(preview.Paired); n > 0 {
			question += fmt.Sprintf(" and pair %d", n)
		}
		fmt.Print(question + "? [y/N] ")
		answer, _ := bufio.NewReader(os.Stdin).ReadString('\n')
		if a := strings.ToLower(strings.TrimSpace(answer)); a != "y" && a != "yes" {
			fmt.Println("Nothing imported.")
			return nil
		}
	}

	done, err := send(true)
	if err != nil {
		return err
	}
	if c.json {
		return client.PrintJSON(done)
	}
	fmt.Printf("Imported %d transaction(s)", len(done.New))
	if len(done.Paired) > 0 {
		fmt.Printf(", paired %d", len(done.Paired))
	}
	if len(done.NewAccounts) > 0 {
		fmt.Printf(" and created %d account(s)", len(done.NewAccounts))
	}
	fmt.Println(".")
	if done.Uncategorised > 0 {
		fmt.Printf("%d are uncategorised: sort them in the app, or give their payees a default category\n"+
			"under Manage › Payees so the next import does it for you.\n", done.Uncategorised)
	}
	return nil
}

// printImport is the preview: what committing would do.
func printImport(file string, res domain.ImportResult) {
	fmt.Printf("%s (%s)\n", file, bankName(res.Source))
	if len(res.NewAccounts) > 0 {
		fmt.Printf("\nNew accounts (%d):\n", len(res.NewAccounts))
		tw := tabwriter.NewWriter(os.Stdout, 0, 4, 2, ' ', 0)
		for _, a := range res.NewAccounts {
			fmt.Fprintf(tw, "  %s\t%s\topens at %s on %s\n", a.Name, a.Type,
				money.New(a.OpeningBalance, a.Currency), a.OpeningDate)
		}
		tw.Flush()
	}

	fmt.Printf("\nTransactions: %d new, %d paired, %d already imported, %d uncategorised\n",
		len(res.New), len(res.Paired), res.Duplicates, res.Uncategorised)
	if len(res.New) > 0 {
		// Banks list rows in their own order (Revolut groups them by
		// product); the preview reads by date.
		rows := slices.Clone(res.New)
		slices.SortStableFunc(rows, func(a, b domain.ImportEntry) int { return strings.Compare(a.Date, b.Date) })
		tw := tabwriter.NewWriter(os.Stdout, 0, 4, 2, ' ', 0)
		for i, e := range rows {
			if i == previewRows {
				break
			}
			what, category := e.Payee, e.Category
			if e.Kind == domain.Transfer {
				what, category = "→ "+e.CounterAccount, "transfer"
			}
			if category == "" {
				category = "—"
			}
			// Imports are AUD only for now; see importer.ParseRevolut.
			fmt.Fprintf(tw, "  %s\t%s\t%10s\t%s\t%s\n", e.Date, e.Account,
				money.New(e.Amount, "AUD").Format(), truncate(what, 38), category)
		}
		tw.Flush()
		if more := len(res.New) - previewRows; more > 0 {
			fmt.Printf("  … and %d more (-json lists every one)\n", more)
		}
	}

	if len(res.Paired) > 0 {
		fmt.Printf("\nPaired (%d): each completes a transaction already in the ledger\n", len(res.Paired))
		for _, e := range res.Paired {
			// A card's payment, completing a wallet top-up already waiting.
			what := fmt.Sprintf("%s: %q → the top-up waiting to be matched", e.Account, e.Description)
			if e.Match == domain.MatchCardTopUp {
				// A wallet's top-up, turning the card's payment into a transfer.
				what = fmt.Sprintf("%s top-up ← %s, now a transfer", e.CounterAccount, e.PairedWith)
			}
			fmt.Printf("  %s  %10s  %s\n", e.Date, money.New(-e.Amount, "AUD").Format(), what)
		}
	}

	printNotes("Check", res.Flagged)
	printNotes("Skipped", res.Skipped)
	fmt.Println()
}

// printNotes lists rows worth a word, under a heading.
func printNotes(heading string, notes []domain.ImportSkip) {
	if len(notes) == 0 {
		return
	}
	fmt.Printf("\n%s (%d):\n", heading, len(notes))
	for _, n := range notes {
		if n.Line > 0 {
			fmt.Printf("  line %d: %s\n", n.Line, n.Reason)
		} else {
			fmt.Printf("  %s\n", n.Reason)
		}
	}
}

// bankName is how the preview names the kind of export it read.
func bankName(source string) string {
	switch source {
	case "revolut":
		return "Revolut statement"
	case "paypal":
		return "PayPal activity"
	}
	return source
}

func truncate(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n-1]) + "…"
}
