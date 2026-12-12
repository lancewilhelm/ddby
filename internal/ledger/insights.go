package ledger

import (
	"context"
	"github.com/lancewilhelm/ddby/internal/decimal"
	"sort"
	"strings"
	"time"
)

type Month struct {
	Month      string            `json:"month"`
	Currency   string            `json:"currency"`
	Income     string            `json:"income"`
	Spending   string            `json:"spending"`
	Savings    string            `json:"savings"`
	Categories map[string]string `json:"categories"`
}
type Recurring struct {
	Merchant string `json:"merchant"`
	Account  string `json:"account"`
	Currency string `json:"currency"`
	Amount   string `json:"amount"`
	Last     int64  `json:"last"`
	Cadence  string `json:"cadence"`
}
type Report struct {
	Months    []Month     `json:"months"`
	Recurring []Recurring `json:"recurring"`
}
type totals struct {
	in, out    decimal.Decimal
	categories map[string]decimal.Decimal
}

func cadence(a, b, c int64) string {
	for _, period := range []struct {
		low, high int64
		name      string
	}{{6, 8, "Weekly"}, {13, 15, "Every two weeks"}, {26, 35, "Monthly"}, {80, 100, "Quarterly"}, {350, 380, "Yearly"}} {
		matches := func(d int64) bool { return d >= period.low*86400 && d <= period.high*86400 }
		if matches(b-a) && matches(c-b) {
			return period.name
		}
	}
	return ""
}

// Cash flow is independent of net-worth inclusion. Transfers are explicitly
// labeled since the two sides need not arrive on the same date or account.
func Insights(ctx context.Context, q DBTX) (Report, error) {
	report := Report{Months: []Month{}, Recurring: []Recurring{}}
	rows, err := q.QueryContext(ctx, `SELECT t.account_key,a.name,a.currency,t.description,t.category,t.posted,t.amount
 FROM categorized t JOIN accounts a ON a.key=t.account_key
 WHERE t.pending=0 AND t.category <> 'Transfer' COLLATE NOCASE ORDER BY t.posted,t.id,t.account_key`)
	if err != nil {
		return report, err
	}
	defer rows.Close()
	monthly := map[[2]string]*totals{}
	type series struct {
		item  Recurring
		dates [3]int64
	}
	charges := map[[4]string]*series{}
	for rows.Next() {
		var key, category, raw string
		var item Recurring
		if err := rows.Scan(&key, &item.Account, &item.Currency, &item.Merchant, &category, &item.Last, &raw); err != nil {
			return report, err
		}
		value, err := decimal.Parse(raw)
		if err != nil {
			return report, err
		}
		k := [2]string{time.Unix(item.Last, 0).UTC().Format("2006-01"), item.Currency}
		group := monthly[k]
		if group == nil {
			group = &totals{categories: map[string]decimal.Decimal{}}
			monthly[k] = group
		}
		if !value.IsNegative() {
			group.in = group.in.Add(value)
			continue
		}
		cost := value.Neg()
		group.out = group.out.Add(cost)
		group.categories[category] = group.categories[category].Add(cost)
		item.Amount = cost.String()
		merchant := strings.ToLower(strings.Join(strings.Fields(item.Merchant), " "))
		if merchant == "" {
			continue
		}
		id := [4]string{key, item.Currency, merchant, item.Amount}
		seq := charges[id]
		if seq == nil {
			seq = &series{}
			charges[id] = seq
		}
		seq.item = item
		seq.dates = [3]int64{seq.dates[1], seq.dates[2], item.Last}
	}
	if err := rows.Err(); err != nil {
		return report, err
	}
	for k, g := range monthly {
		m := Month{Month: k[0], Currency: k[1], Income: g.in.String(), Spending: g.out.String(), Savings: g.in.Add(g.out.Neg()).String(), Categories: map[string]string{}}
		for name, sum := range g.categories {
			m.Categories[name] = sum.String()
		}
		report.Months = append(report.Months, m)
	}
	sort.Slice(report.Months, func(i, j int) bool {
		a, b := report.Months[i], report.Months[j]
		if a.Month == b.Month {
			return a.Currency < b.Currency
		}
		return a.Month > b.Month
	})
	for _, s := range charges {
		if s.dates[0] == 0 {
			continue
		}
		s.item.Cadence = cadence(s.dates[0], s.dates[1], s.dates[2])
		if s.item.Cadence != "" {
			report.Recurring = append(report.Recurring, s.item)
		}
	}
	sort.Slice(report.Recurring, func(i, j int) bool { return report.Recurring[i].Last > report.Recurring[j].Last })
	return report, nil
}

type Change struct {
	Name     string `json:"name"`
	Currency string `json:"currency"`
	Before   string `json:"before"`
	After    string `json:"after"`
	Delta    string `json:"delta"`
}

func Changes(ctx context.Context, q DBTX, from, to int64) ([]Change, error) {
	var n int
	if err := q.QueryRowContext(ctx, "SELECT count(*) FROM net_worth_snapshots WHERE id IN (?,?)", from, to).Scan(&n); err != nil {
		return nil, err
	}
	if n != 2 {
		return nil, &ValidationError{Message: "Choose two different snapshots."}
	}
	rows, err := q.QueryContext(ctx, `SELECT snapshot_id,account_key,name,currency,reported_balance,balance_override,account_type,included,sign_mode
 FROM net_worth_snapshot_accounts WHERE snapshot_id IN (?,?) ORDER BY snapshot_id=?`, from, to, to)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	type pair struct {
		name          string
		before, after decimal.Decimal
	}
	pairs := map[[2]string]*pair{}
	for rows.Next() {
		var id int64
		var a Account
		if err := rows.Scan(&id, &a.Key, &a.Name, &a.Currency, &a.Balance, &a.BalanceOverride, &a.AccountType, &a.Included, &a.SignMode); err != nil {
			return nil, err
		}
		summary := CalculateNetWorth([]Account{a})
		if len(summary.Groups) == 0 {
			continue
		}
		v, err := decimal.Parse(summary.Groups[0].NetWorth)
		if err != nil {
			return nil, err
		}
		key := [2]string{a.Key, a.Currency}
		p := pairs[key]
		if p == nil {
			p = &pair{}
			pairs[key] = p
		}
		p.name = a.Name
		if id == from {
			p.before = v
		} else {
			p.after = v
		}
	}
	result := []Change{}
	for k, p := range pairs {
		result = append(result, Change{p.name, k[1], p.before.String(), p.after.String(), p.after.Add(p.before.Neg()).String()})
	}
	sort.Slice(result, func(i, j int) bool { return result[i].Name < result[j].Name })
	return result, rows.Err()
}
