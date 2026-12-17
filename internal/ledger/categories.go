package ledger

import (
	"context"
	"strings"
	"unicode"
)

type CategoryEdit struct {
	Original string `json:"original,omitempty"`
	Pattern  string `json:"pattern"`
	Category string `json:"category"`
	Account  string `json:"account"`
	ID       string `json:"id"`
}

func Rules(ctx context.Context, q DBTX) ([]CategoryEdit, error) {
	rows, err := q.QueryContext(ctx, "SELECT pattern, category FROM category_rules ORDER BY length(pattern) DESC,pattern")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := []CategoryEdit{}
	for rows.Next() {
		var r CategoryEdit
		if err := rows.Scan(&r.Pattern, &r.Category); err != nil {
			return nil, err
		}
		result = append(result, r)
	}
	return result, rows.Err()
}

// Empty categories remove a rule or return a transaction to automatic matching.
func SetCategory(ctx context.Context, q DBTX, e CategoryEdit) error {
	p, c := strings.TrimSpace(e.Pattern), strings.TrimSpace(e.Category)
	if len(c) > 80 || len(p) > 240 || strings.IndexFunc(p+c, unicode.IsControl) >= 0 || strings.EqualFold(c, "Uncategorized") {
		return &ValidationError{Message: "Use a shorter rule or category. Uncategorized is reserved."}
	}
	if p != "" && e.Account == "" && e.ID == "" {
		if c == "" {
			_, err := q.ExecContext(ctx, "DELETE FROM category_rules WHERE pattern=?", p)
			return err
		}
		if e.Original != "" {
			res, err := q.ExecContext(ctx, "UPDATE OR IGNORE category_rules SET pattern=?,category=? WHERE pattern=?", p, c, e.Original)
			if err != nil {
				return err
			}
			if n, _ := res.RowsAffected(); n == 0 {
				return &ValidationError{Message: "That phrase already exists or the original rule has changed."}
			}
			return nil
		}
		_, err := q.ExecContext(ctx, "INSERT OR REPLACE INTO category_rules VALUES (?,?)", p, c)
		return err
	}
	if p != "" || e.Account == "" || e.ID == "" {
		return &ValidationError{Message: "Choose a transaction or a merchant pattern."}
	}
	if c == "" {
		_, err := q.ExecContext(ctx, "DELETE FROM category_overrides WHERE account_key=? AND id=?", e.Account, e.ID)
		return err
	}
	res, err := q.ExecContext(ctx, "INSERT OR REPLACE INTO category_overrides SELECT account_key,id,? FROM transactions WHERE account_key=? AND id=? AND pending=0", c, e.Account, e.ID)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return &ValidationError{Message: "Only posted transactions can be edited."}
	}
	return nil
}

// CategoryNames includes saved labels beyond the current transaction page.
// Keep the fixed list used by AI separate from personal category names.
func CategoryNames(ctx context.Context, q DBTX) ([]string, error) {
	rows, err := q.QueryContext(ctx, `
 SELECT category FROM category_overrides
 UNION SELECT category FROM category_rules
 UNION SELECT category FROM allocations
 UNION SELECT category FROM automatic_categories
 UNION SELECT category FROM learned_preferences WHERE category<>''
 UNION SELECT 'Transfers' WHERE EXISTS(SELECT 1 FROM transfer_pairs)
 ORDER BY category COLLATE NOCASE`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	names := append([]string(nil), StandardCategories...)
	seen := map[string]bool{"uncategorized": true}
	for _, name := range names {
		seen[strings.ToLower(name)] = true
	}
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			return nil, err
		}
		k := strings.ToLower(name)
		if !seen[k] {
			names = append(names, name)
			seen[k] = true
		}
	}
	return names, rows.Err()
}
