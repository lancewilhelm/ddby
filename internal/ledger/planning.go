package ledger

import (
	"context"
	"database/sql"
	"regexp"
	"strings"
	"unicode"

	"github.com/lancewilhelm/ddby/internal/decimal"
)

var suffix = regexp.MustCompile(`(?i)(?:\s+(?:#\s*|ref\s*|store\s*)?[0-9]{3,}|\s*\*[a-z0-9]{6,})+$`)
var amazon = regexp.MustCompile(`^(?:AMZN (?:MKT|MARKET)|AMAZON(?:\.COM| MKT| MARKET|\*|$))`)

func Merchant(raw string) string {
	name := strings.ToUpper(strings.Join(strings.Fields(raw), " "))
	if strings.HasPrefix(name, "AMAZON PRIME") || strings.HasPrefix(name, "AMZN PRIME") {
		return "AMAZON PRIME"
	}
	if amazon.MatchString(name) {
		return "AMAZON"
	}
	return strings.TrimSpace(suffix.ReplaceAllString(name, ""))
}

var transferWord = regexp.MustCompile(`(?i)\b(transfer|xfer|credit card payment|card payment|payment thank you|payment received)\b`)

// MatchTransfers rebuilds the candidate pairs inside the import transaction.
// Both rows must have exactly one candidate, even when several payments coincide.
func MatchTransfers(ctx context.Context, tx *sql.Tx) error {
	rows, err := tx.QueryContext(ctx, `SELECT t.account_key,t.id,t.amount,t.posted,t.description,a.currency FROM transactions t JOIN accounts a ON a.key=t.account_key WHERE pending=0 ORDER BY t.posted`)
	if err != nil {
		return err
	}
	defer rows.Close()
	type key struct{ account, id string }
	type payment struct {
		key
		date int64
		hint bool
	}
	recent := map[[2]string][]payment{}
	candidates := map[key][]key{}
	for rows.Next() {
		var p payment
		var raw, desc, currency string
		if err := rows.Scan(&p.account, &p.id, &raw, &p.date, &desc, &currency); err != nil {
			return err
		}
		value, e := decimal.Parse(raw)
		if e != nil || value.IsZero() {
			continue
		}
		p.hint = transferWord.MatchString(desc)
		opposite := [2]string{currency, value.Neg().String()}
		list := recent[opposite]
		for len(list) > 0 && p.date-list[0].date > 3*86400 {
			list = list[1:]
		}
		recent[opposite] = list
		for _, other := range list {
			if p.account != other.account && (p.hint || other.hint) {
				candidates[p.key] = append(candidates[p.key], other.key)
				candidates[other.key] = append(candidates[other.key], p.key)
			}
		}
		k := [2]string{currency, value.String()}
		recent[k] = append(recent[k], p)
	}
	if err := rows.Err(); err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, "DELETE FROM transfer_pairs"); err != nil {
		return err
	}
	for k, peers := range candidates {
		if len(peers) != 1 || len(candidates[peers[0]]) != 1 {
			continue
		}
		if _, err = tx.ExecContext(ctx, "INSERT INTO transfer_pairs VALUES(?,?,?,?)", k.account, k.id, peers[0].account, peers[0].id); err != nil {
			return err
		}
	}
	return nil
}

type Part struct {
	Category string `json:"category"`
	Amount   string `json:"amount"`
}
type Split struct {
	Account string `json:"account"`
	ID      string `json:"id"`
	Parts   []Part `json:"parts"`
}

func positive(raw string) (decimal.Decimal, bool) {
	if !amountPattern.MatchString(raw) {
		return decimal.Zero(), false
	}
	n, err := decimal.Parse(raw)
	return n, err == nil && !n.IsNegative() && !n.IsZero()
}
func validLabel(v string) bool {
	return v != "" && len(v) <= 80 && strings.IndexFunc(v, unicode.IsControl) < 0
}
func SaveSplit(ctx context.Context, d *sql.DB, in Split) error {
	tx, err := d.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var raw string
	err = tx.QueryRowContext(ctx, "SELECT amount FROM transactions WHERE account_key=? AND id=? AND pending=0", in.Account, in.ID).Scan(&raw)
	if err == sql.ErrNoRows {
		return &ValidationError{Message: "Choose a posted transaction."}
	}
	if err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, "DELETE FROM allocations WHERE account_key=? AND id=?", in.Account, in.ID); err != nil {
		return err
	}
	if len(in.Parts) == 0 {
		return tx.Commit()
	}
	total, err := decimal.Parse(raw)
	if err != nil {
		return err
	}
	remain := total
	seen := map[string]bool{}
	invalid := &ValidationError{Message: "Use 2–12 distinct categories with positive amounts totaling the full transaction."}
	if len(in.Parts) < 2 || len(in.Parts) > 12 {
		return invalid
	}
	for _, part := range in.Parts {
		name := strings.TrimSpace(part.Category)
		lower := strings.ToLower(name)
		amount, ok := positive(part.Amount)
		if !validLabel(name) || lower == "uncategorized" || seen[lower] || !ok {
			return invalid
		}
		seen[lower] = true
		if total.IsNegative() {
			amount = amount.Neg()
		}
		remain = remain.Add(amount.Neg())
		if _, err = tx.ExecContext(ctx, "INSERT INTO allocations VALUES(?,?,?,?)", in.Account, in.ID, name, amount.String()); err != nil {
			return err
		}
	}
	if !remain.IsZero() {
		return invalid
	}
	return tx.Commit()
}

type Target struct {
	Kind     string `json:"kind"`
	Name     string `json:"name"`
	Currency string `json:"currency"`
	Target   string `json:"target"`
	Saved    string `json:"saved"`
}

func SaveTarget(ctx context.Context, q DBTX, t Target, remove bool) error {
	t.Name = strings.TrimSpace(t.Name)
	t.Currency = strings.ToUpper(t.Currency)
	if !validLabel(t.Name) || !currencyPattern.MatchString(t.Currency) || (t.Kind != "budget" && t.Kind != "goal") {
		return &ValidationError{Message: "Choose a name, type and three-letter currency."}
	}
	if remove {
		_, err := q.ExecContext(ctx, "DELETE FROM targets WHERE kind=? AND name=? AND currency=?", t.Kind, t.Name, t.Currency)
		return err
	}
	if t.Kind == "budget" || t.Saved == "" {
		t.Saved = "0"
	}
	_, ok := positive(t.Target)
	if !ok || !amountPattern.MatchString(t.Saved) || strings.HasPrefix(t.Saved, "-") {
		return &ValidationError{Message: "Use a positive target and a nonnegative saved amount."}
	}
	_, err := q.ExecContext(ctx, "INSERT OR REPLACE INTO targets VALUES(?,?,?,?,?)", t.Kind, t.Name, t.Currency, t.Target, t.Saved)
	return err
}
func Targets(ctx context.Context, q DBTX) ([]Target, error) {
	rows, err := q.QueryContext(ctx, "SELECT kind,name,currency,target,saved FROM targets ORDER BY kind,name")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Target{}
	for rows.Next() {
		var t Target
		if err = rows.Scan(&t.Kind, &t.Name, &t.Currency, &t.Target, &t.Saved); err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, rows.Err()
}
