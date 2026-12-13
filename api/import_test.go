package api

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"testing"
)

// A made-up export with the header a real Revolut statement has.
const revolutExport = "Type,Product,Started Date,Completed Date,Description,Amount,Fee,Currency,State,Balance\n" +
	"Card Payment,Current,2026-11-02 08:00:00,2026-11-02 09:00:00,Corner Store,-5.00,0.00,AUD,COMPLETED,95.00\n" +
	"Card Payment,Current,2026-11-03 08:00:00,,Corner Store,-3.00,0.00,AUD,PENDING,\n"

type importOut struct {
	Committed   bool `json:"committed"`
	NewAccounts []struct {
		Name           string `json:"name"`
		OpeningBalance int64  `json:"openingBalance"`
	} `json:"newAccounts"`
	New []struct {
		Date   string `json:"date"`
		Amount int64  `json:"amount"`
		Payee  string `json:"payee"`
	} `json:"new"`
	Duplicates    int `json:"duplicates"`
	Uncategorised int `json:"uncategorised"`
	Skipped       []struct {
		Line   int    `json:"line"`
		Reason string `json:"reason"`
	} `json:"skipped"`
}

func TestImportPreviewsAFileInHomeThenAppliesIt(t *testing.T) {
	s, l := newTestServer(t, 1)
	home := t.TempDir()
	t.Setenv("HOME", home)
	if err := os.WriteFile(filepath.Join(home, "statement.csv"), []byte(revolutExport), 0o644); err != nil {
		t.Fatal(err)
	}

	code, body := call(t, s, http.MethodPost, "/api/import",
		map[string]any{"source": "revolut", "path": "~/statement.csv"})
	if code != http.StatusOK {
		t.Fatalf("preview: %d %s", code, body)
	}
	var preview importOut
	if err := json.Unmarshal(body, &preview); err != nil {
		t.Fatal(err)
	}
	if preview.Committed || len(preview.NewAccounts) != 1 || preview.NewAccounts[0].OpeningBalance != 10000 ||
		len(preview.New) != 1 || preview.New[0].Payee != "Corner Store" ||
		len(preview.Skipped) != 1 || preview.Uncategorised != 1 {
		t.Errorf("preview = %s", body)
	}
	if accounts, _ := l.Accounts(t.Context()); len(accounts) != 0 {
		t.Errorf("the preview wrote %d accounts", len(accounts))
	}

	code, body = call(t, s, http.MethodPost, "/api/import",
		map[string]any{"source": "revolut", "path": "~/statement.csv", "commit": true})
	if code != http.StatusOK {
		t.Fatalf("commit: %d %s", code, body)
	}
	if accounts, _ := l.Accounts(t.Context()); len(accounts) != 1 || accounts[0].Name != "Revolut" {
		t.Errorf("accounts after commit = %+v", accounts)
	}
}

func TestImportRefusesWhatItCannotRead(t *testing.T) {
	s, _ := newTestServer(t, 1)
	home := t.TempDir()
	t.Setenv("HOME", home)
	if err := os.WriteFile(filepath.Join(home, "other.csv"), []byte("Date,Amount\n2026-11-01,5\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	for name, in := range map[string]map[string]any{
		"unknown bank":       {"source": "mybank", "path": "~/other.csv"},
		"outside home":       {"source": "revolut", "path": "/etc/passwd"},
		"not a Revolut file": {"source": "revolut", "path": "~/other.csv"},
	} {
		code, body := call(t, s, http.MethodPost, "/api/import", in)
		var out map[string]string
		_ = json.Unmarshal(body, &out)
		if code != http.StatusUnprocessableEntity || out["error"] == "" {
			t.Errorf("%s: %d %s, want 422 with a reason", name, code, body)
		}
	}
}
