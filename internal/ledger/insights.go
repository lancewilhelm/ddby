package ledger

import (
	"context"
	"github.com/lancewilhelm/ddby/internal/decimal"
	"sort"
	"strconv"
	"time"
)

type Month struct {
	DailySpending map[int]string    `json:"dailySpending,omitempty"`
	Month         string            `json:"month"`
	Currency      string            `json:"currency"`
	Income        string            `json:"income"`
	Spending      string            `json:"spending"`
	Savings       string            `json:"savings"`
	Categories    map[string]string `json:"categories"`
}
type Recurring struct {
	Merchant string `json:"merchant"`
	Account  string `json:"account"`
	Currency string `json:"currency"`
	Amount   string `json:"amount"`
	Last     int64  `json:"last"`
	Cadence  string `json:"cadence"`
	key, id  string
}
type Report struct {
	Weeks     []Month     `json:"weeks"`
	Alerts    []Alert     `json:"alerts"`
	Paychecks []Recurring `json:"paychecks"`
	Months    []Month     `json:"months"`
	Recurring []Recurring `json:"recurring"`
}
type totals struct {
	in, out    decimal.Decimal
	daily      map[int]decimal.Decimal
	categories map[string]decimal.Decimal
}

const day = 86400

type period struct {
	low, high int64 // the gap between two charges, in days
	name      string
	perYear   int
	grace     int64 // days past the expected date before a charge counts as missed
}

var periods = []period{
	{6, 8, "Weekly", 52, 4},
	{13, 15, "Every two weeks", 26, 4},
	{26, 35, "Monthly", 12, 10},
	{80, 100, "Quarterly", 4, 10},
	{350, 380, "Yearly", 1, 15},
}

func periodOf(gap int64) *period {
	for i, p := range periods {
		if gap >= p.low*day && gap <= p.high*day {
			return &periods[i]
		}
	}
	return nil
}

func periodNamed(name string) *period {
	for i := range periods {
		if periods[i].name == name {
			return &periods[i]
		}
	}
	return nil
}

// after returns the next expected date. Months keep the day of the month where
// it exists, so January 31 is followed by the last day of February.
func (p period) after(posted int64) int64 {
	if p.perYear > 12 {
		return posted + int64(364/p.perYear)*day
	}
	at := time.Unix(posted, 0).UTC()
	first := at.AddDate(0, 12/p.perYear, 1-at.Day())
	end := first.AddDate(0, 1, -1).Day()
	return first.AddDate(0, 0, min(at.Day(), end)-1).Unix()
}

func cadence(a, b, c int64) string {
	if p := periodOf(b - a); p != nil && p == periodOf(c-b) {
		return p.name
	}
	return ""
}

// Reports use posted allocations for totals. Pattern detection uses unsplit
// payments so parts of one purchase cannot be mistaken for repeated charges.
func Insights(ctx context.Context, q DBTX) (Report, error) {
	report := Report{Months: []Month{}, Weeks: []Month{}, Recurring: []Recurring{}, Paychecks: []Recurring{}, Alerts: []Alert{}}
	rows, err := q.QueryContext(ctx, `SELECT t.account_key,t.id,a.name,a.currency,t.description,t.category,t.posted,t.amount,t.source
 FROM entries t JOIN accounts a ON a.key=t.account_key
 WHERE t.pending=0 AND lower(t.category) NOT IN ('transfer','transfers') ORDER BY t.posted,t.id,t.account_key`)
	if err != nil {
		return report, err
	}
	defer rows.Close()
	monthly, weekly := buckets{}, buckets{}
	series := map[[4]string][]Recurring{}
	for rows.Next() {
		var key, category, raw, source string
		var item Recurring
		if err := rows.Scan(&key, &item.id, &item.Account, &item.Currency, &item.Merchant, &category, &item.Last, &raw, &source); err != nil {
			return report, err
		}
		value, err := decimal.Parse(raw)
		if err != nil {
			return report, err
		}
		posted := time.Unix(item.Last, 0).UTC()
		month := monthly.add(posted.Format("2006-01"), item.Currency, category, value)
		if value.IsNegative() {
			if month.daily == nil {
				month.daily = map[int]decimal.Decimal{}
			}
			month.daily[posted.Day()] = month.daily[posted.Day()].Add(value.Neg())
		}
		weekly.add(WeekStart(posted).Format(time.DateOnly), item.Currency, category, value)
		if source == "Split" || value.IsZero() {
			continue
		}
		item.Merchant = Merchant(item.Merchant)
		if item.Merchant == "" {
			continue
		}
		direction := "income"
		if value.IsNegative() {
			direction = "expense"
			value = value.Neg()
		}
		item.Amount = value.String()
		item.key = key
		k := [4]string{key, item.Currency, item.Merchant, direction}
		series[k] = append(series[k], item)
	}
	if err := rows.Err(); err != nil {
		return report, err
	}
	report.Months = monthly.list()
	report.Weeks = weekly.list()
	for k, events := range series {
		report.detect(events, k[3] == "income")
	}
	sort.Slice(report.Recurring, func(i, j int) bool { return report.Recurring[i].Last > report.Recurring[j].Last })
	sort.Slice(report.Alerts, func(i, j int) bool { return report.Alerts[i].Last > report.Alerts[j].Last })
	return report, nil
}

func WeekStart(day time.Time) time.Time {
	day = day.UTC().Truncate(24 * time.Hour)
	return day.AddDate(0, 0, -(int(day.Weekday())+6)%7)
}

type buckets map[[2]string]*totals

func (b buckets) add(period, currency, category string, value decimal.Decimal) *totals {
	key := [2]string{period, currency}
	g := b[key]
	if g == nil {
		g = &totals{categories: map[string]decimal.Decimal{}}
		b[key] = g
	}
	if value.IsNegative() {
		cost := value.Neg()
		g.out = g.out.Add(cost)
		g.categories[category] = g.categories[category].Add(cost)
	} else {
		g.in = g.in.Add(value)
	}
	return g
}
func (b buckets) list() []Month {
	result := []Month{}
	for k, g := range b {
		m := Month{Month: k[0], Currency: k[1], Income: g.in.String(), Spending: g.out.String(), Savings: g.in.Add(g.out.Neg()).String(), Categories: map[string]string{}}
		if len(g.daily) > 0 {
			m.DailySpending = make(map[int]string, len(g.daily))
			for day, sum := range g.daily {
				m.DailySpending[day] = sum.String()
			}
		}
		for name, sum := range g.categories {
			m.Categories[name] = sum.String()
		}
		result = append(result, m)
	}
	sort.Slice(result, func(i, j int) bool {
		a, b := result[i], result[j]
		if a.Month == b.Month {
			return a.Currency < b.Currency
		}
		return a.Month > b.Month
	})
	return result
}

// Alert points at the transaction that triggered it so Transactions can flag
// that row.
type Alert struct {
	Recurring
	Kind       string `json:"kind"`
	Previous   string `json:"previous"`
	AccountKey string `json:"accountKey"`
	ID         string `json:"id"`
}

func (r *Report) alert(e Recurring, kind, previous string) {
	r.Alerts = append(r.Alerts, Alert{e, kind, previous, e.key, e.id})
}

func (r *Report) detect(events []Recurring, income bool) {
	for i, e := range events {
		if i == 0 {
			continue
		}
		prev := events[i-1]
		if !income && e.Amount == prev.Amount && e.Last-prev.Last <= 86400 {
			r.alert(e, "Possible duplicate", prev.Amount)
		}
		if i < 2 {
			continue
		}
		e.Cadence = cadence(events[i-2].Last, prev.Last, e.Last)
		stable := events[i-2].Amount == prev.Amount
		if !income && stable && e.Cadence != "" && e.Amount != prev.Amount {
			r.alert(e, "Recurring price change", prev.Amount)
		} else if !income && i >= 3 {
			prior := []float64{}
			for _, past := range events[max(0, i-9):i] {
				n, _ := strconv.ParseFloat(past.Amount, 64)
				prior = append(prior, n)
			}
			sort.Float64s(prior)
			median := (prior[(len(prior)-1)/2] + prior[len(prior)/2]) / 2
			n, _ := strconv.ParseFloat(e.Amount, 64)
			if n >= 2*median {
				r.alert(e, "Unusual spending", strconv.FormatFloat(median, 'f', -1, 64))
			}
		}
		if i != len(events)-1 || e.Cadence == "" || (!stable && e.Amount != prev.Amount) {
			continue
		}
		if income {
			r.Paychecks = append(r.Paychecks, e)
		} else {
			r.Recurring = append(r.Recurring, e)
		}
	}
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
