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
	Account      string `json:"account"`
	Name         string `json:"name"`
	ID           string `json:"id"`
	Merchant     string `json:"merchant"`
	Description  string `json:"description"`
	Note         string `json:"note,omitempty"`
	Category     string `json:"category"`
	Source       string `json:"source"`
	Confidence   string `json:"confidence"`
	AICategory   string `json:"aiCategory,omitempty"`
	AIConfidence string `json:"aiConfidence,omitempty"`
	Approvals    int    `json:"approvals"`
	Currency     string `json:"currency"`
	Amount       string `json:"amount"`
	Posted       int64  `json:"posted"`
	EditedRule   bool   `json:"editedRule,omitempty"`
	row          int64
}

type AISuggestion struct {
	Account    string
	ID         string
	Category   string
	Confidence string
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
	var learned map[[3]string]*LearnedRule
	if !audit {
		var err error
		learned, err = learnedMatches(ctx, q)
		if err != nil {
			return nil, err
		}
	}
	auditInt := 0
	if audit {
		auditInt = 1
	}
	rows, err := q.QueryContext(ctx, `SELECT e.account_key,e.id,a.name,e.description,e.category,e.source,a.currency,e.amount,e.posted,t.rowid,coalesce(ac.approvals,0),coalesce(ais.category,''),coalesce(ais.confidence,''),coalesce(n.note,'')
 FROM entries e JOIN accounts a ON a.key=e.account_key JOIN transactions t USING(account_key,id)
 LEFT JOIN transaction_notes n USING(account_key,id)
 LEFT JOIN automatic_categories ac USING(account_key,id)
 LEFT JOIN ai_suggestions ais ON ais.account_key=e.account_key AND ais.id=e.id AND ais.audit=?
 WHERE e.pending=0 AND ((? AND e.source IN ('Manual','Automatic','Rule')) OR (NOT ? AND e.source='Unmatched'))
 ORDER BY e.posted DESC,e.id,e.account_key`, auditInt, audit, audit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := []Suggestion{}
	for rows.Next() {
		var s Suggestion
		if err := rows.Scan(&s.Account, &s.ID, &s.Name, &s.Description, &s.Category, &s.Source, &s.Currency, &s.Amount, &s.Posted, &s.row, &s.Approvals, &s.AICategory, &s.AIConfidence, &s.Note); err != nil {
			return nil, err
		}
		s.Merchant = Merchant(s.Description)
		if audit {
			if s.Source == "Automatic" {
				s.Confidence = "High"
				s.EditedRule = s.Approvals == 0
			} else {
				s.Approvals = 0
			}
		} else {
			s.Category = ""
			s.Approvals = 0
			if rule := learned[s.group()]; rule != nil && rule.Confidence != "" {
				s.Category, s.Confidence = rule.Category, rule.Confidence
				s.EditedRule = rule.Status == "Edited"
				if !s.EditedRule {
					s.Approvals = rule.Approvals
				}
			}
			if s.Confidence == "High" {
				s.AICategory, s.AIConfidence = "", ""
			}
		}
		items = append(items, s)
	}
	return items, rows.Err()
}

func SaveAISuggestions(ctx context.Context, db *sql.DB, audit bool, items []AISuggestion) error {
	if len(items) == 0 {
		return nil
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	query := `INSERT OR REPLACE INTO ai_suggestions(account_key,id,audit,category,confidence)
 SELECT account_key,id,0,?,? FROM entries
 WHERE account_key=? AND id=? AND pending=0 AND source='Unmatched'`
	if audit {
		query = `INSERT OR REPLACE INTO ai_suggestions(account_key,id,audit,category,confidence)
 SELECT account_key,id,1,?,? FROM entries
 WHERE account_key=? AND id=? AND pending=0 AND source IN ('Manual','Automatic','Rule')`
	}
	stmt, err := tx.PrepareContext(ctx, query)
	if err != nil {
		return err
	}
	defer stmt.Close()
	for _, item := range items {
		if _, err := stmt.ExecContext(ctx, item.Category, item.Confidence, item.Account, item.ID); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func ClearAISuggestions(ctx context.Context, q DBTX, audit bool) error {
	auditInt := 0
	if audit {
		auditInt = 1
	}
	_, err := q.ExecContext(ctx, "DELETE FROM ai_suggestions WHERE audit=?", auditInt)
	return err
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
