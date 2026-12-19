package ledger

import (
	"cmp"
	"context"
	"database/sql"
	"math"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/lancewilhelm/ddby/internal/decimal"
)

const (
	SubscriptionPossible  = "possible"
	SubscriptionConfirmed = "confirmed"
	SubscriptionDismissed = "dismissed"
)

// Subscription is one series of charges at a merchant on one account. Two plans
// at the same merchant with different prices are separate series.
type Subscription struct {
	Account     string `json:"account"`
	ID          string `json:"id"` // the latest charge; any charge in the series identifies it
	AccountName string `json:"accountName"`
	Merchant    string `json:"merchant"`
	Description string `json:"description"`
	Currency    string `json:"currency"`
	Amount      string `json:"amount"`
	Previous    string `json:"previous,omitempty"` // the charge before, when its price differed
	Yearly      string `json:"yearly"`
	Cadence     string `json:"cadence"`
	// CadenceGuessed is set when neither the charges nor the user established the cadence.
	CadenceGuessed bool   `json:"cadenceGuessed"`
	Charges        int    `json:"charges"`
	Last           int64  `json:"last"`
	Next           int64  `json:"next"`
	Active         bool   `json:"active"` // false once an expected charge did not arrive
	Reason         string `json:"reason"` // regular, repeat, service or manual
	Status         string `json:"status"`
}

// SubscriptionTotal adds up active series only.
type SubscriptionTotal struct {
	Currency        string `json:"currency"`
	ConfirmedYearly string `json:"confirmedYearly"`
	PossibleYearly  string `json:"possibleYearly"`
	confirmed       decimal.Decimal
	possible        decimal.Decimal
}

type SubscriptionReport struct {
	Subscriptions []Subscription      `json:"subscriptions"`
	Totals        []SubscriptionTotal `json:"totals"`
	Cadences      []string            `json:"cadences"`
}

type charge struct {
	account, id, accountName, description, currency, category string
	amount                                                    decimal.Decimal
	posted, asOf                                              int64
	mark, cadence                                             string
}

type series struct {
	merchant string
	service  *service
	charges  []charge
	// merchantCharges counts every charge at this merchant, on any account.
	merchantCharges int
}

// service is a merchant that mostly sells subscriptions, so a single charge is
// worth showing. Patterns match anywhere in an upper-case description.
type service struct {
	name     string
	yearly   bool
	patterns []string
}

var services = []service{
	{"1Password", false, []string{"1PASSWORD"}},
	{"Adobe", false, []string{"ADOBE"}},
	{"Amazon Prime", true, []string{"AMAZON PRIME", "AMZN PRIME"}},
	{"Apple", false, []string{"APPLE.COM/BILL", "APPLE.COM/US"}},
	{"Audible", false, []string{"AUDIBLE"}},
	{"Barnes & Noble Membership", true, []string{"B&N MEMBERSHIP"}},
	{"Bitwarden", true, []string{"BITWARDEN"}},
	{"Canva", false, []string{"CANVA"}},
	{"ChatGPT", false, []string{"CHATGPT"}},
	{"Claude", false, []string{"ANTHROPIC* CLAUDE", "CLAUDE.AI"}},
	{"Costco Membership", true, []string{"COSTCO *ANNUAL", "COSTCO MEMBERSHIP"}},
	{"Crunchyroll", false, []string{"CRUNCHYROLL"}},
	{"Cursor", false, []string{"CURSOR, AI", "CURSOR AI", "CURSOR.COM"}},
	{"DashPass", false, []string{"DASHPASS"}},
	{"Disney+", false, []string{"DISNEY PLUS", "DISNEYPLUS", "DISNEY+"}},
	{"Dropbox", false, []string{"DROPBOX"}},
	{"Duolingo", true, []string{"DUOLINGO"}},
	{"ESPN+", false, []string{"ESPN PLUS", "ESPN+"}},
	{"Figma", false, []string{"FIGMA"}},
	{"Fubo", false, []string{"FUBOTV", "FUBO TV"}},
	{"GitHub", false, []string{"GITHUB"}},
	{"Google One", false, []string{"GOOGLE ONE", "GOOGLE *GOOGLE ONE", "GOOGLE STORAGE"}},
	{"Grok", false, []string{"GROK XAI", "SUPERGROK"}},
	{"HBO Max", false, []string{"HBOMAX", "HBO MAX"}},
	{"HelloFresh", false, []string{"HELLOFRESH"}},
	{"Hulu", false, []string{"HULU"}},
	{"Kindle Unlimited", false, []string{"KINDLE UNLTD", "KINDLE UNLIMITED"}},
	{"LinkedIn", false, []string{"LINKEDIN"}},
	{"Microsoft 365", false, []string{"MICROSOFT 365", "MICROSOFT*365", "MICROSOFT*MICROSOFT 365"}},
	{"Midjourney", false, []string{"MIDJOURNEY"}},
	{"Netflix", false, []string{"NETFLIX"}},
	{"New York Times", false, []string{"NYTIMES", "NEW YORK TIMES"}},
	{"NordVPN", false, []string{"NORDVPN"}},
	{"Notion", false, []string{"NOTION LABS", "NOTION.SO"}},
	{"Paramount+", false, []string{"PARAMOUNT+", "PARAMOUNT PLUS"}},
	{"Patreon", false, []string{"PATREON"}},
	{"Peacock", false, []string{"PEACOCK"}},
	{"Peloton", false, []string{"PELOTON"}},
	{"Planet Fitness", false, []string{"PLANET FIT"}},
	{"Prime Video", false, []string{"PRIME VIDEO"}},
	{"Proton", false, []string{"PROTON AG", "PROTONMAIL", "PROTONVPN"}},
	{"SiriusXM", false, []string{"SIRIUSXM", "SIRIUS XM"}},
	{"Sling TV", false, []string{"SLING TV", "SLING.COM"}},
	{"Spotify", false, []string{"SPOTIFY"}},
	{"Strava", true, []string{"STRAVA"}},
	{"Substack", false, []string{"SUBSTACK"}},
	{"Uber One", false, []string{"UBER ONE"}},
	{"Walmart+", false, []string{"WALMART+", "WMT PLUS"}},
	{"Wall Street Journal", false, []string{"WALL STREET JOURNAL", "WALL-ST-JOURNAL", "D J*WALL"}},
	{"Washington Post", false, []string{"WASHINGTON POST", "WASHPOST"}},
	{"Xbox Game Pass", false, []string{"GAME PASS"}},
	{"YouTube Premium", false, []string{"YOUTUBEPREM", "YOUTUBE PREM"}},
	{"YouTube TV", false, []string{"YOUTUBE TV", "YOUTUBETV"}},
}

// identify names the merchant and reports whether it is known to sell
// subscriptions. A known name also groups descriptions that carry a new code on
// every charge.
func identify(description string) (string, *service) {
	upper := strings.ToUpper(strings.Join(strings.Fields(description), " "))
	for i := range services {
		for _, pattern := range services[i].patterns {
			if strings.Contains(upper, pattern) {
				return services[i].name, &services[i]
			}
		}
	}
	merchant := Merchant(description)
	// Card annual fees belong to the Cards page.
	if (strings.Contains(upper, "SUBSCRI") || strings.Contains(upper, "MEMBERSHIP")) && !strings.Contains(upper, "MEMBERSHIP FEE") {
		return merchant, &service{name: merchant}
	}
	return merchant, nil
}

// Subscriptions lists confirmed, possible and dismissed series of charges.
func Subscriptions(ctx context.Context, q DBTX, now time.Time) (SubscriptionReport, error) {
	report := SubscriptionReport{Subscriptions: []Subscription{}, Totals: []SubscriptionTotal{}}
	for _, p := range periods {
		report.Cadences = append(report.Cadences, p.name)
	}
	all, err := chargeSeries(ctx, q)
	if err != nil {
		return report, err
	}
	totals := map[string]*SubscriptionTotal{}
	for _, s := range all {
		item, ok := s.describe(now)
		if !ok {
			continue
		}
		report.Subscriptions = append(report.Subscriptions, item)
		if !item.Active || item.Status == SubscriptionDismissed {
			continue
		}
		total := totals[item.Currency]
		if total == nil {
			total = &SubscriptionTotal{Currency: item.Currency}
			totals[item.Currency] = total
		}
		yearly, err := decimal.Parse(item.Yearly)
		if err != nil {
			return report, err
		}
		if item.Status == SubscriptionConfirmed {
			total.confirmed = total.confirmed.Add(yearly)
		} else {
			total.possible = total.possible.Add(yearly)
		}
	}
	for _, t := range totals {
		t.ConfirmedYearly, t.PossibleYearly = t.confirmed.String(), t.possible.String()
		report.Totals = append(report.Totals, *t)
	}
	slices.SortFunc(report.Totals, func(a, b SubscriptionTotal) int { return cmp.Compare(a.Currency, b.Currency) })
	slices.SortFunc(report.Subscriptions, func(a, b Subscription) int {
		return cmp.Or(cmp.Compare(a.Merchant, b.Merchant), cmp.Compare(a.Account, b.Account), cmp.Compare(b.Last, a.Last), cmp.Compare(a.ID, b.ID))
	})
	return report, nil
}

type SubscriptionInput struct {
	Account string `json:"account"`
	ID      string `json:"id"`
	Status  string `json:"status"` // confirmed, dismissed or empty to undo
	Cadence string `json:"cadence"`
}

// SetSubscription records the user's decision about the series that holds one
// charge. The decision stays with the series as later charges join it.
func SetSubscription(ctx context.Context, d *sql.DB, in SubscriptionInput) error {
	if in.Status != "" && in.Status != SubscriptionConfirmed && in.Status != SubscriptionDismissed {
		return &ValidationError{Message: "Confirm or dismiss the subscription."}
	}
	if in.Cadence != "" && !slices.ContainsFunc(periods, func(p period) bool { return p.name == in.Cadence }) {
		return &ValidationError{Message: "Choose how often the subscription renews."}
	}
	tx, err := d.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	all, err := chargeSeries(ctx, tx)
	if err != nil {
		return err
	}
	for _, s := range all {
		if !slices.ContainsFunc(s.charges, func(c charge) bool { return c.account == in.Account && c.id == in.ID }) {
			continue
		}
		for _, c := range s.charges {
			if c.mark == "" {
				continue
			}
			if _, err := tx.ExecContext(ctx, "DELETE FROM subscription_marks WHERE account_key=? AND id=?", c.account, c.id); err != nil {
				return err
			}
		}
		if in.Status != "" {
			if _, err := tx.ExecContext(ctx, "INSERT INTO subscription_marks(account_key,id,status,cadence) VALUES(?,?,?,?)", in.Account, in.ID, in.Status, in.Cadence); err != nil {
				return err
			}
		}
		return tx.Commit()
	}
	return &NotFoundError{Message: "Choose a posted charge."}
}

// chargeSeries groups every posted charge by account, currency and merchant,
// then separates the charges that belong to different plans.
func chargeSeries(ctx context.Context, q DBTX) ([]series, error) {
	rows, err := q.QueryContext(ctx, `SELECT t.account_key,t.id,a.name,a.currency,a.balance_date,t.description,t.category,t.posted,t.original,
 coalesce(m.status,''),coalesce(m.cadence,'')
 FROM entries t JOIN accounts a ON a.key=t.account_key LEFT JOIN subscription_marks m ON m.account_key=t.account_key AND m.id=t.id
 WHERE t.pending=0 ORDER BY t.posted,t.id,t.account_key,t.category`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	type group struct{ account, currency, merchant string }
	groups := map[group][]series{}
	counts := map[[2]string]int{}
	order := []group{}
	var previous [2]string
	for rows.Next() {
		var c charge
		var raw string
		if err := rows.Scan(&c.account, &c.id, &c.accountName, &c.currency, &c.asOf, &c.description, &c.category, &c.posted, &raw, &c.mark, &c.cadence); err != nil {
			return nil, err
		}
		// A split charge has one row per part, all with the original amount.
		if key := [2]string{c.account, c.id}; key == previous {
			continue
		} else {
			previous = key
		}
		if c.amount, err = decimal.Parse(raw); err != nil {
			return nil, err
		}
		if !c.amount.IsNegative() {
			continue
		}
		c.amount = c.amount.Neg()
		merchant, known := identify(c.description)
		if merchant == "" {
			continue
		}
		key := group{c.account, c.currency, merchant}
		if groups[key] == nil {
			order = append(order, key)
		}
		groups[key] = addCharge(groups[key], merchant, known, c)
		counts[[2]string{c.currency, merchant}]++
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	result := []series{}
	for _, key := range order {
		for _, s := range groups[key] {
			s.merchantCharges = counts[[2]string{key.currency, key.merchant}]
			result = append(result, s)
		}
	}
	return result, nil
}

// addCharge continues the series with the same price, or else the one with the
// closest price whose next charge is due. Anything else starts a new series.
func addCharge(all []series, merchant string, known *service, c charge) []series {
	best, distance := -1, math.Inf(1)
	for i, s := range all {
		last := s.charges[len(s.charges)-1]
		gap := c.posted - last.posted
		if last.amount.String() == c.amount.String() && gap >= 6*day {
			best = i
			break
		}
		if p := periodOf(gap); p != nil && p.low >= 26 {
			if d := math.Abs(number(last.amount) - number(c.amount)); d < distance {
				best, distance = i, d
			}
		}
	}
	if best < 0 {
		return append(all, series{merchant: merchant, service: known, charges: []charge{c}})
	}
	all[best].charges = append(all[best].charges, c)
	return all
}

func number(d decimal.Decimal) float64 {
	n, _ := strconv.ParseFloat(d.String(), 64)
	return n
}

// evidence says why a series looks like a subscription, or "" when it does not.
func (s series) evidence() string {
	n := len(s.charges)
	last := s.charges[n-1]
	if isTransfer(last.category) {
		return ""
	}
	if s.service == nil {
		// Regular lunches and grocery runs repeat too.
		if strings.EqualFold(last.category, "Dining & Drinks") || strings.EqualFold(last.category, "Groceries") || transferWord.MatchString(last.description) {
			return ""
		}
	}
	same := func(i, j int) bool { return s.charges[i].amount.String() == s.charges[j].amount.String() }
	if n >= 3 && (same(n-1, n-2) || same(n-2, n-3)) && cadence(s.charges[n-3].posted, s.charges[n-2].posted, last.posted) != "" {
		return "regular"
	}
	if n == 2 && same(0, 1) && (s.service != nil || s.merchantCharges == 2) {
		if p := periodOf(last.posted - s.charges[0].posted); p != nil && p.low >= 26 {
			return "repeat"
		}
	}
	if s.service != nil {
		return "service"
	}
	return ""
}

func isTransfer(category string) bool {
	return strings.EqualFold(category, "Transfer") || strings.EqualFold(category, "Transfers")
}

// describe reports false for a series that needs no decision from the user.
func (s series) describe(now time.Time) (Subscription, bool) {
	n := len(s.charges)
	last := s.charges[n-1]
	item := Subscription{
		Account: last.account, ID: last.id, AccountName: last.accountName, Merchant: s.merchant, Description: last.description,
		Currency: last.currency, Amount: last.amount.String(), Charges: n, Last: last.posted, Reason: s.evidence(), Status: SubscriptionPossible,
	}
	// The latest decision wins when imported history joins two decided series.
	chosen := ""
	for _, c := range s.charges {
		if c.mark != "" {
			item.Status, chosen = c.mark, c.cadence
		}
	}
	if item.Reason == "" {
		if item.Status == SubscriptionPossible {
			return item, false
		}
		item.Reason = "manual"
	}
	var current *period
	if chosen != "" {
		current = periodNamed(chosen)
	} else if n > 1 {
		current = periodOf(last.posted - s.charges[n-2].posted)
	}
	if current == nil {
		item.CadenceGuessed = true
		current = periodNamed("Monthly")
		if s.service != nil && s.service.yearly {
			current = periodNamed("Yearly")
		}
	} else if n > 1 && s.charges[n-2].amount.String() != last.amount.String() {
		item.Previous = s.charges[n-2].amount.String()
	}
	item.Cadence = current.name
	yearly := decimal.Zero()
	for range current.perYear {
		yearly = yearly.Add(last.amount)
	}
	item.Yearly = yearly.String()
	item.Next = current.after(last.posted)
	// Judge a missed charge by how far the account's data reaches, so that a
	// stale connection does not make every subscription look canceled.
	asOf := min(now.Unix(), last.asOf)
	item.Active = asOf <= item.Next+current.grace*day
	if item.Status == SubscriptionPossible && !item.Active {
		// With a guessed cadence the charge may be yearly. Otherwise it stopped.
		return item, item.CadenceGuessed && asOf <= last.posted+380*day
	}
	return item, true
}
