package ledger

import (
	"context"
	"database/sql"
	"strings"
)

var StandardCategories = []string{
	"Financial", "Entertainment", "Dining & Drinks", "Groceries", "Shopping", "Gifts & Donations",
	"Pets", "Transportation", "Family & Kids", "Services", "Education", "Housing", "Income", "Transfers",
	"Health & Wellness", "Other", "Bills & Utilities", "Travel",
}

type Suggestion struct {
	Account     string `json:"account"`
	Name        string `json:"name"`
	ID          string `json:"id"`
	Merchant    string `json:"merchant"`
	Description string `json:"description"`
	Category    string `json:"category"`
	Source      string `json:"source"`
	Confidence  string `json:"confidence"`
	Approvals   int    `json:"approvals"`
	Currency    string `json:"currency"`
	Amount      string `json:"amount"`
	Posted      int64  `json:"posted"`
	row         int64
}

func (s Suggestion) group() [3]string {
	direction := "credit"
	if strings.HasPrefix(s.Amount, "-") {
		direction = "debit"
	}
	return [3]string{s.Merchant, direction, s.Currency}
}

func Inbox(ctx context.Context, q DBTX) ([]Suggestion, error) { return ReviewItems(ctx, q, false) }

// Only explicit choices teach future suggestions. Splits and paired transfers
// have separate editors and must never be approved as single purchases.
func ReviewItems(ctx context.Context, q DBTX, audit bool) ([]Suggestion, error) {
	rows, err := q.QueryContext(ctx, `SELECT e.account_key,e.id,a.name,e.description,e.category,e.source,a.currency,e.amount,e.posted,t.rowid,coalesce(ac.approvals,0)
 FROM entries e JOIN accounts a ON a.key=e.account_key JOIN transactions t USING(account_key,id)
 LEFT JOIN automatic_categories ac USING(account_key,id)
 WHERE e.pending=0 AND e.source IN ('Manual','Unmatched','Automatic','Rule') AND (? OR e.source IN ('Manual','Unmatched'))
 ORDER BY e.posted DESC,e.id,e.account_key`, audit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	type evidence struct {
		category string
		count    int
	}
	learned := map[[3]string]evidence{}
	items := []Suggestion{}
	for rows.Next() {
		var s Suggestion
		if err := rows.Scan(&s.Account, &s.ID, &s.Name, &s.Description, &s.Category, &s.Source, &s.Currency, &s.Amount, &s.Posted, &s.row, &s.Approvals); err != nil {
			return nil, err
		}
		s.Merchant = Merchant(s.Description)
		if !audit && s.Source == "Manual" && s.Merchant != "" {
			k := s.group()
			e := learned[k]
			if e.count == 0 {
				e.category = s.Category
			} else if e.category != s.Category {
				e.category = ""
			}
			e.count++
			learned[k] = e
		}
		if audit == (s.Source != "Unmatched") {
			if s.Source == "Automatic" {
				s.Confidence = "High"
			} else {
				s.Approvals = 0
			}
			items = append(items, s)
		}
	}
	if !audit {
		for i := range items {
			s := &items[i]
			e := learned[s.group()]
			s.Category = e.category
			if e.category != "" {
				s.Approvals = e.count
				s.Confidence = "Medium"
				if e.count >= 3 && !strings.EqualFold(e.category, "Transfer") && !strings.EqualFold(e.category, "Transfers") && !strings.EqualFold(e.category, "Other") && !transferWord.MatchString(s.Merchant) {
					s.Confidence = "High"
				}
			}
		}
	}
	return items, rows.Err()
}

func AutoEnabled(ctx context.Context, q DBTX) (bool, error) {
	var enabled bool
	err := q.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM category_preferences WHERE enabled=1)").Scan(&enabled)
	return enabled, err
}

func CategorizeNew(ctx context.Context, tx *sql.Tx, before int64) error {
	enabled, err := AutoEnabled(ctx, tx)
	if err != nil || !enabled {
		return err
	}
	items, err := Inbox(ctx, tx)
	if err != nil {
		return err
	}
	for _, s := range items {
		if s.row <= before || s.Confidence != "High" {
			continue
		}
		if _, err := tx.ExecContext(ctx, "INSERT INTO automatic_categories VALUES(?,?,?,?)", s.Account, s.ID, s.Category, s.Approvals); err != nil {
			return err
		}
	}
	return nil
}
