package domain

import (
	"context"
	"fmt"
)

// UncategorisedPayee is one payee with transactions still uncategorised in
// one direction. A payee with uncategorised money both out and in is listed
// once for each, since the category for each differs.
type UncategorisedPayee struct {
	PayeeID string `json:"payeeId"`
	Name    string `json:"name"`
	Kind    Kind   `json:"kind"`
	Count   int    `json:"count"`
	// Total is the rows' sum in the reference currency, signed.
	Total int64 `json:"total"`
}

// UncategorisedPayees lists what is left to sort, payee by payee, most money
// first: the sort that pays off soonest comes first. Transfers, deleted rows
// and rows naming no payee are left out.
func (l *Ledger) UncategorisedPayees(ctx context.Context) ([]UncategorisedPayee, error) {
	rows, err := l.db.QueryContext(ctx, `SELECT p.id, p.name, t.kind, COUNT(*), SUM(t.base_amount)
		FROM transactions t JOIN payees p ON p.id=t.payee_id
		WHERE t.deleted_at IS NULL AND t.category_id='sys-uncategorised' AND t.kind IN ('expense','income')
		GROUP BY p.id, t.kind
		ORDER BY ABS(SUM(t.base_amount)) DESC, p.name`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []UncategorisedPayee{}
	for rows.Next() {
		var p UncategorisedPayee
		if err := rows.Scan(&p.PayeeID, &p.Name, &p.Kind, &p.Count, &p.Total); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

// CategorisePayee books a payee to a category from now on and sorts what it
// left uncategorised so far: the category becomes the payee's default, which
// later imports follow, and every uncategorised row of the payee going the
// category's way (out for an expense category, in for income) is booked to
// it, in one write. Rows already booked are left as they are. It returns how
// many rows were sorted.
func (l *Ledger) CategorisePayee(ctx context.Context, payeeRef, categoryRef string) (int64, error) {
	p, err := l.Payee(ctx, payeeRef)
	if err != nil {
		return 0, err
	}
	c, err := l.Category(ctx, categoryRef)
	if err != nil {
		return 0, err
	}
	if c.System {
		return 0, fmt.Errorf("%s is kept by the ledger itself; choose one of your categories", c.Name)
	}

	// A category for the other direction would sort none of the rows left,
	// which is a slip in the picking rather than a choice.
	var same, other int
	if err := l.db.QueryRowContext(ctx, `SELECT
			COALESCE(SUM(kind=?),0), COALESCE(SUM(kind<>?),0)
		FROM transactions WHERE payee_id=? AND deleted_at IS NULL
			AND category_id='sys-uncategorised' AND kind IN ('expense','income')`,
		c.Kind, c.Kind, p.ID).Scan(&same, &other); err != nil {
		return 0, err
	}
	if same == 0 && other > 0 {
		return 0, fmt.Errorf("%s is an %s category, but what %s has left to sort is not %s", c.Name, c.Kind, p.Name, c.Kind)
	}

	tx, err := l.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, `UPDATE payees SET default_category_id=? WHERE id=?`, c.ID, p.ID); err != nil {
		return 0, err
	}
	// Split rows carry their categories on their lines, and are left alone.
	res, err := tx.ExecContext(ctx, `UPDATE transactions SET category_id=?, modified_at=?
		WHERE payee_id=? AND deleted_at IS NULL AND category_id='sys-uncategorised' AND kind=?
			AND id NOT IN (SELECT transaction_id FROM splits)`,
		c.ID, l.stamp(), p.ID, c.Kind)
	if err != nil {
		return 0, err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return 0, err
	}
	return n, tx.Commit()
}
