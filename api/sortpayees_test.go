package api

import (
	"encoding/json"
	"net/http"
	"testing"

	"github.com/karamble/omarchy-omabudget/domain"
)

func TestPayeesLeftToSortAreListedAndSortedThroughTheAPI(t *testing.T) {
	s, l := newTestServer(t, 1)
	main := mustAccount(t, l, "Main", domain.Checking, 100000)
	mustAdd(t, l, domain.Transaction{Kind: domain.Expense, AccountID: main.ID, Amount: 1200, PayeeName: "Corner Store", Date: "2026-09-02"})
	mustAdd(t, l, domain.Transaction{Kind: domain.Expense, AccountID: main.ID, Amount: 800, PayeeName: "Corner Store", Date: "2026-09-03"})

	code, body := call(t, s, http.MethodGet, "/api/payees/uncategorised", nil)
	var left []domain.UncategorisedPayee
	if err := json.Unmarshal(body, &left); err != nil || code != http.StatusOK || len(left) != 1 || left[0].Count != 2 {
		t.Fatalf("uncategorised: %d %s", code, body)
	}

	code, body = call(t, s, http.MethodPost, "/api/payees/"+left[0].PayeeID+"/sort", map[string]string{"category": "Salary"})
	if code != http.StatusUnprocessableEntity {
		t.Errorf("an income category for spending: %d %s, want 422", code, body)
	}

	code, body = call(t, s, http.MethodPost, "/api/payees/"+left[0].PayeeID+"/sort", map[string]string{"category": "Groceries"})
	var out struct {
		Sorted int64 `json:"sorted"`
	}
	if err := json.Unmarshal(body, &out); err != nil || code != http.StatusOK || out.Sorted != 2 {
		t.Errorf("sort: %d %s, want 2 sorted", code, body)
	}

}
