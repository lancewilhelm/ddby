package ledger

import (
	"context"
	"sort"
	"strings"
	"unicode"
)

type LearnedRule struct {
	Merchant   string `json:"merchant"`
	Direction  string `json:"direction"`
	Currency   string `json:"currency"`
	Category   string `json:"category"`
	Approvals  int    `json:"approvals"`
	Confidence string `json:"confidence"`
	Status     string `json:"status"`
}

type LearnedEdit struct {
	Merchant, Direction, Currency, Category, Action string
}

// Rebuild from explicit choices so corrections, splits and removals immediately
// change the evidence. Neither automatic matches nor phrase rules teach themselves.
func learnedMatches(ctx context.Context, q DBTX) (map[[3]string]*LearnedRule, error) {
	rows, err := q.QueryContext(ctx, `SELECT t.description,t.amount,a.currency,o.category FROM category_overrides o
 JOIN transactions t USING(account_key,id) JOIN accounts a ON a.key=t.account_key
 WHERE t.pending=0 AND NOT EXISTS(SELECT 1 FROM allocations s WHERE s.account_key=t.account_key AND s.id=t.id)
 ORDER BY o.rowid`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	matches := map[[3]string]*LearnedRule{}
	for rows.Next() {
		var s Suggestion
		if err := rows.Scan(&s.Description, &s.Amount, &s.Currency, &s.Category); err != nil {
			return nil, err
		}
		s.Merchant = Merchant(s.Description)
		if s.Merchant == "" {
			continue
		}
		if strings.EqualFold(s.Category, "Transfer") || strings.EqualFold(s.Category, "Transfers") {
			s.Category = "Transfers"
		}
		key := s.group()
		rule := matches[key]
		if rule == nil {
			rule = &LearnedRule{Merchant: key[0], Direction: key[1], Currency: key[2], Category: s.Category, Status: "Learned"}
			matches[key] = rule
		}
		rule.Approvals++
		if !strings.EqualFold(rule.Category, s.Category) {
			rule.Category, rule.Confidence, rule.Status = "", "", "Mixed"
			continue
		}
		rule.Confidence = "Medium"
		if rule.Approvals >= 3 && !strings.EqualFold(rule.Category, "Other") && (rule.Category == "Transfers" || !transferWord.MatchString(rule.Merchant)) {
			rule.Confidence = "High"
		}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	prefs, err := q.QueryContext(ctx, "SELECT merchant,direction,currency,category FROM learned_preferences")
	if err != nil {
		return nil, err
	}
	defer prefs.Close()
	for prefs.Next() {
		var key [3]string
		var category string
		if err := prefs.Scan(&key[0], &key[1], &key[2], &category); err != nil {
			return nil, err
		}
		rule := matches[key]
		if rule == nil {
			rule = &LearnedRule{Merchant: key[0], Direction: key[1], Currency: key[2]}
			matches[key] = rule
		}
		if category == "" {
			rule.Status, rule.Confidence = "Disabled", ""
		} else {
			rule.Status, rule.Category, rule.Confidence = "Edited", category, "High"
		}
	}
	return matches, prefs.Err()
}

func LearnedRules(ctx context.Context, q DBTX) ([]LearnedRule, error) {
	matches, err := learnedMatches(ctx, q)
	if err != nil {
		return nil, err
	}
	rules := make([]LearnedRule, 0, len(matches))
	for _, r := range matches {
		rules = append(rules, *r)
	}
	sort.Slice(rules, func(i, j int) bool {
		a, b := rules[i], rules[j]
		if a.Approvals != b.Approvals {
			return a.Approvals > b.Approvals
		}
		if a.Merchant != b.Merchant {
			return a.Merchant < b.Merchant
		}
		if a.Direction != b.Direction {
			return a.Direction < b.Direction
		}
		return a.Currency < b.Currency
	})
	return rules, nil
}

func SetLearnedRule(ctx context.Context, q DBTX, e LearnedEdit) error {
	key := [3]string{e.Merchant, e.Direction, e.Currency}
	matches, err := learnedMatches(ctx, q)
	if err != nil {
		return err
	}
	if matches[key] == nil {
		return &ValidationError{Message: "Refresh the list and choose an existing match."}
	}
	c := strings.TrimSpace(e.Category)
	switch e.Action {
	case "restore":
		_, err = q.ExecContext(ctx, "DELETE FROM learned_preferences WHERE merchant=? AND direction=? AND currency=?", e.Merchant, e.Direction, e.Currency)
		return err
	case "disable":
		c = ""
	case "edit":
		if c == "" || len(c) > 80 || strings.IndexFunc(c, unicode.IsControl) >= 0 || strings.EqualFold(c, "Uncategorized") {
			return &ValidationError{Message: "Choose a valid category of up to 80 bytes."}
		}
	default:
		return &ValidationError{Message: "Choose edit, disable or restore."}
	}
	_, err = q.ExecContext(ctx, "INSERT OR REPLACE INTO learned_preferences VALUES(?,?,?,?)", e.Merchant, e.Direction, e.Currency, c)
	return err
}
