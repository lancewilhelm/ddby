package ledger

import (
	"context"
	"fmt"
	"github.com/lancewilhelm/ddby/internal/decimal"
	"sort"
	"strings"
	"time"
)

type Suggestion struct {
	Account     string `json:"account"`
	ID          string `json:"id"`
	Merchant    string `json:"merchant"`
	Description string `json:"description"`
	Category    string `json:"category"`
	Currency    string `json:"currency"`
	Amount      string `json:"amount"`
	Posted      int64  `json:"posted"`
}

func Inbox(ctx context.Context, q DBTX) ([]Suggestion, error) {
	rows, err := q.QueryContext(ctx, `SELECT account_key,id,description,category,source,currency,amount,posted FROM entries JOIN accounts ON key=account_key WHERE pending=0 AND source IN ('Manual','Unmatched') ORDER BY posted DESC,id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	learned := map[string]string{}
	result := []Suggestion{}
	for rows.Next() {
		var s Suggestion
		var source string
		if err := rows.Scan(&s.Account, &s.ID, &s.Description, &s.Category, &source, &s.Currency, &s.Amount, &s.Posted); err != nil {
			return nil, err
		}
		s.Merchant = Merchant(s.Description)
		if source == "Manual" {
			if previous, ok := learned[s.Merchant]; ok && previous != s.Category {
				learned[s.Merchant] = ""
			} else {
				learned[s.Merchant] = s.Category
			}
		} else {
			result = append(result, s)
		}
	}
	for i := range result {
		result[i].Category = learned[result[i].Merchant]
	}
	return result, rows.Err()
}

// Brief summarizes the most recently completed UTC period.
func (r Report) Brief(now time.Time, monthly bool) string {
	start := WeekStart(now).AddDate(0, 0, -7)
	period := start.Format(time.DateOnly)
	label := "Week of " + period
	data := r.Weeks
	if monthly {
		now = now.UTC()
		start = time.Date(now.Year(), now.Month()-1, 1, 0, 0, 0, 0, time.UTC)
		period = start.Format("2006-01")
		label = start.Format("January 2006")
		data = r.Months
	}
	previous := start.AddDate(0, 0, -7).Format(time.DateOnly)
	if monthly {
		previous = start.AddDate(0, -1, 0).Format("2006-01")
	}
	prior := map[string]string{}
	for _, m := range data {
		if m.Month == previous {
			prior[m.Currency] = m.Spending
		}
	}
	lines := []string{label}
	for _, m := range data {
		if m.Month != period {
			continue
		}
		lines = append(lines, fmt.Sprintf("%s · Income %s · Spending %s · Net %s", m.Currency, m.Income, m.Spending, m.Savings))
		if old, ok := prior[m.Currency]; ok {
			oldValue, _ := decimal.Parse(old)
			newValue, _ := decimal.Parse(m.Spending)
			diff := newValue.Add(oldValue.Neg())
			direction := "up"
			if diff.IsNegative() {
				direction = "down"
				diff = diff.Neg()
			}
			if diff.IsZero() {
				lines = append(lines, "Spending was unchanged.")
			} else {
				lines = append(lines, fmt.Sprintf("Spending was %s %s %s from the prior period.", direction, diff.String(), m.Currency))
			}
		}
	}
	if len(lines) == 1 {
		lines = append(lines, "No posted cash flow recorded.")
	}
	end := start.AddDate(0, 0, 7)
	if monthly {
		end = start.AddDate(0, 1, 0)
	}
	count := 0
	for _, a := range r.Alerts {
		if a.Last >= start.Unix() && a.Last < end.Unix() {
			count++
		}
	}
	if count > 0 {
		lines = append(lines, fmt.Sprintf("Spending alerts to review: %d", count))
	}
	return strings.Join(lines, "\n")
}

// Answer returns recorded totals for periods explicitly requested. Never infer
// a zero for a missing month or combine different currencies.
func (r Report) Answer(question string, now time.Time) string {
	q := strings.ToLower(question)
	if strings.Contains(q, "last week") {
		return r.Brief(now, false)
	}
	now = now.UTC()
	periods := map[string]bool{}
	if strings.Contains(q, "last month") {
		periods[now.AddDate(0, 0, 1-now.Day()).AddDate(0, -1, 0).Format("2006-01")] = true
	}
	if strings.Contains(q, "this month") {
		periods[now.Format("2006-01")] = true
	}
	for _, m := range r.Months {
		stamp, _ := time.Parse("2006-01", m.Month)
		if strings.Contains(q, m.Month) || strings.Contains(q, strings.ToLower(stamp.Format("January 2006"))) {
			periods[m.Month] = true
		}
	}
	lines := []string{}
	for _, m := range r.Months {
		if !periods[m.Month] {
			continue
		}
		lines = append(lines, fmt.Sprintf("%s · %s · Income %s · Spending %s · Net %s", m.Month, m.Currency, m.Income, m.Spending, m.Savings))
		names := []string{}
		for name := range m.Categories {
			names = append(names, name)
		}
		sort.Strings(names)
		for _, name := range names {
			lines = append(lines, fmt.Sprintf("  %s · %s %s", name, m.Categories[name], m.Currency))
		}
	}
	return strings.Join(lines, "\n")
}
