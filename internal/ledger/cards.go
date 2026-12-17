package ledger

import (
	"context"
	_ "embed"
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/lancewilhelm/ddby/internal/decimal"
)

//go:embed cardcatalog.json
var cardCatalogJSON []byte

// CardBenefitDef describes one recurring benefit of a card product.
type CardBenefitDef struct {
	ID           string            `json:"id"`
	Name         string            `json:"name"`
	Amount       string            `json:"amount"`
	Period       string            `json:"period"`
	Years        int               `json:"years,omitempty"`
	Unit         string            `json:"unit,omitempty"`
	Patterns     []string          `json:"patterns,omitempty"`
	MonthAmounts map[string]string `json:"monthAmounts,omitempty"`
	Detail       string            `json:"detail,omitempty"`
}

// CardProduct is a card in the built-in catalog.
type CardProduct struct {
	ID           string           `json:"id"`
	Name         string           `json:"name"`
	Fee          string           `json:"fee"`
	AccountMatch [][]string       `json:"accountMatch,omitempty"`
	Benefits     []CardBenefitDef `json:"benefits"`
}

var cardCatalog = func() []CardProduct {
	var c struct{ Products []CardProduct }
	if err := json.Unmarshal(cardCatalogJSON, &c); err != nil {
		panic("card catalog: " + err.Error())
	}
	return c.Products
}()

// CardPeriods lists the reset periods a custom benefit can use.
var CardPeriods = []string{"monthly", "quarterly", "semiannual", "annual", "cardmember"}

var (
	benefitAmountPattern = regexp.MustCompile(`^\d{1,7}(?:\.\d{1,2})?$`)
	datePattern          = regexp.MustCompile(`^\d{4}-\d{2}-\d{2}$`)
)

// creditLookback limits how far back credits are read. Multi-year benefits
// such as Global Entry need the longest window.
const creditLookbackYears = 5

// unsortedWindow is how far back a credit that matches no benefit is offered for sorting.
const unsortedWindow = 120 * 24 * time.Hour

func cardProduct(id string) (CardProduct, bool) {
	i := slices.IndexFunc(cardCatalog, func(p CardProduct) bool { return p.ID == id })
	if i < 0 {
		return CardProduct{}, false
	}
	return cardCatalog[i], true
}

// SuggestCardProduct guesses the catalog product from an account's name and institution.
func SuggestCardProduct(name, institution string) string {
	text := strings.ToLower(name + " " + institution)
	for _, p := range cardCatalog {
		for _, terms := range p.AccountMatch {
			if !slices.ContainsFunc(terms, func(t string) bool { return !strings.Contains(text, t) }) {
				return p.ID
			}
		}
	}
	return ""
}

// CardBenefit is one benefit's progress in its current period.
type CardBenefit struct {
	ID             string   `json:"id"`
	Name           string   `json:"name"`
	Detail         string   `json:"detail,omitempty"`
	Period         string   `json:"period"`
	Years          int      `json:"years,omitempty"`
	Unit           string   `json:"unit"`
	Amount         string   `json:"amount"`
	BaseAmount     string   `json:"baseAmount"`
	DefaultAmount  string   `json:"defaultAmount"`
	Used           string   `json:"used"`
	Remaining      string   `json:"remaining"`
	Start          int64    `json:"start"`
	End            int64    `json:"end"`
	Tracked        bool     `json:"tracked"`
	Custom         bool     `json:"custom"`
	Patterns       []string `json:"patterns"`
	LastUsed       int64    `json:"lastUsed,omitempty"`
	PartialHistory bool     `json:"partialHistory"`
}

// CardCredit is a matched statement credit or a use logged by hand.
type CardCredit struct {
	Manual      bool   `json:"manual"`
	ID          string `json:"id"`
	Benefit     string `json:"benefit"`
	BenefitName string `json:"benefitName"`
	Posted      int64  `json:"posted"`
	Amount      string `json:"amount"`
	Unit        string `json:"unit"`
	Description string `json:"description"`
}

// Card is a linked credit card account with its benefits.
type Card struct {
	Account      string        `json:"account"`
	Name         string        `json:"name"`
	Institution  string        `json:"institution"`
	Currency     string        `json:"currency"`
	Product      string        `json:"product"`
	ProductName  string        `json:"productName"`
	Owner        string        `json:"owner"`
	Anniversary  int           `json:"anniversary"`
	Fee          string        `json:"fee"`
	DefaultFee   string        `json:"defaultFee"`
	Captured     string        `json:"captured"`
	HistoryStart int64         `json:"historyStart"`
	Benefits     []CardBenefit `json:"benefits"`
	Recent       []CardCredit  `json:"recent"`
}

// CardCandidate is a credit card account that is not linked to a product yet.
type CardCandidate struct {
	Account     string `json:"account"`
	Name        string `json:"name"`
	Institution string `json:"institution"`
	Suggested   string `json:"suggested"`
}

// UnsortedCredit is a statement credit on a linked card that matched no benefit.
type UnsortedCredit struct {
	Account     string `json:"account"`
	CardName    string `json:"cardName"`
	ID          string `json:"id"`
	Posted      int64  `json:"posted"`
	Amount      string `json:"amount"`
	Description string `json:"description"`
}

// CardSummary totals dollar benefits across the cards in a report.
type CardSummary struct {
	Year     int    `json:"year"`
	Captured string `json:"captured"`
	Fees     string `json:"fees"`
	// Next reset: the dollar value still unused in benefits whose period ends soonest.
	ResetsAt  int64  `json:"resetsAt"`
	Remaining string `json:"remaining"`
	Unused    int    `json:"unused"`
}

// CardReport is everything the Cards page needs.
type CardReport struct {
	Cards      []Card           `json:"cards"`
	Owners     []string         `json:"owners"`
	Candidates []CardCandidate  `json:"candidates"`
	Unsorted   []UnsortedCredit `json:"unsorted"`
	Summary    CardSummary      `json:"summary"`
	Products   []CardProduct    `json:"products"`
	Periods    []string         `json:"periods"`
}

type benefitSetting struct {
	amount *string
	hidden bool
}

type creditRow struct {
	account, id, description string
	posted                   int64
	amount                   decimal.Decimal
}

type useRow struct {
	id                     int64
	account, benefit, note string
	usedOn                 int64
	amount                 decimal.Decimal
}

func monthStart(y, m int) time.Time { return time.Date(y, time.Month(m), 1, 0, 0, 0, 0, time.UTC) }

// benefitPeriod returns the current period [start, end) in UTC, matching the
// UTC months used elsewhere in DDBY. Multi-year benefits are handled by the caller.
func benefitPeriod(kind string, anniversary int, now time.Time) (time.Time, time.Time) {
	y, m := now.Year(), int(now.Month())
	var start time.Time
	switch kind {
	case "monthly":
		start = monthStart(y, m)
		return start, start.AddDate(0, 1, 0)
	case "quarterly":
		start = monthStart(y, (m-1)/3*3+1)
		return start, start.AddDate(0, 3, 0)
	case "semiannual":
		start = monthStart(y, (m-1)/6*6+1)
		return start, start.AddDate(0, 6, 0)
	case "cardmember":
		if m < anniversary {
			y--
		}
		start = monthStart(y, anniversary)
		return start, start.AddDate(1, 0, 0)
	default:
		start = monthStart(y, 1)
		return start, start.AddDate(1, 0, 0)
	}
}

// matchBenefit finds the benefit for a credit description. A learned rule
// wins, and an empty rule marks the credit as not a benefit. Otherwise the
// longest matching catalog pattern wins.
func matchBenefit(description string, rules map[string]string, defs []CardBenefitDef) (benefit string, matched bool) {
	lower := strings.ToLower(strings.TrimSpace(description))
	if b, ok := rules[lower]; ok {
		return b, true
	}
	best := -1
	for _, d := range defs {
		for _, p := range d.Patterns {
			if p != "" && len(p) > best && strings.Contains(lower, strings.ToLower(p)) {
				benefit, best = d.ID, len(p)
			}
		}
	}
	return benefit, best >= 0
}

func looksLikeCredit(description string) bool {
	lower := strings.ToLower(description)
	return strings.Contains(lower, "credit") && !strings.Contains(lower, "payment") && !strings.Contains(lower, "autopay")
}

func cardDefs(product CardProduct, custom []CardBenefitDef) []CardBenefitDef {
	return append(slices.Clone(product.Benefits), custom...)
}

// CardBenefits builds the Cards report. An owner limits the cards and summary to that owner.
func CardBenefits(ctx context.Context, q DBTX, owner string, now time.Time) (CardReport, error) {
	now = now.UTC()
	report := CardReport{Cards: []Card{}, Owners: []string{}, Candidates: []CardCandidate{}, Unsorted: []UnsortedCredit{}, Products: cardCatalog, Periods: CardPeriods}

	rows, err := q.QueryContext(ctx, `SELECT l.account_key,a.name,a.institution,a.currency,l.product,l.owner,l.anniversary,coalesce(l.fee,''),
 coalesce((SELECT min(posted) FROM transactions t WHERE t.account_key=l.account_key),0)
 FROM card_links l JOIN accounts a ON a.key=l.account_key ORDER BY l.owner='',l.owner COLLATE NOCASE,a.name COLLATE NOCASE,a.key`)
	if err != nil {
		return report, err
	}
	var all []Card
	for rows.Next() {
		var c Card
		if err := rows.Scan(&c.Account, &c.Name, &c.Institution, &c.Currency, &c.Product, &c.Owner, &c.Anniversary, &c.Fee, &c.HistoryStart); err != nil {
			rows.Close()
			return report, err
		}
		all = append(all, c)
	}
	if err := rows.Close(); err != nil {
		return report, err
	}
	if err := rows.Err(); err != nil {
		return report, err
	}

	settings := map[[2]string]benefitSetting{}
	if err := eachRow(ctx, q, "SELECT account_key,benefit,amount,hidden FROM card_benefit_settings", nil, func(r scanner) error {
		var account, benefit string
		var s benefitSetting
		if err := r.Scan(&account, &benefit, &s.amount, &s.hidden); err != nil {
			return err
		}
		settings[[2]string{account, benefit}] = s
		return nil
	}); err != nil {
		return report, err
	}
	custom := map[string][]CardBenefitDef{}
	if err := eachRow(ctx, q, "SELECT id,account_key,name,amount,period,pattern FROM card_custom_benefits ORDER BY id", nil, func(r scanner) error {
		var id int64
		var account, pattern string
		var d CardBenefitDef
		if err := r.Scan(&id, &account, &d.Name, &d.Amount, &d.Period, &pattern); err != nil {
			return err
		}
		d.ID = "custom-" + strconv.FormatInt(id, 10)
		if pattern != "" {
			d.Patterns = []string{pattern}
		}
		custom[account] = append(custom[account], d)
		return nil
	}); err != nil {
		return report, err
	}
	rules := map[string]map[string]string{}
	if err := eachRow(ctx, q, "SELECT account_key,description,benefit FROM card_credit_rules", nil, func(r scanner) error {
		var account, description, benefit string
		if err := r.Scan(&account, &description, &benefit); err != nil {
			return err
		}
		if rules[account] == nil {
			rules[account] = map[string]string{}
		}
		rules[account][strings.ToLower(strings.TrimSpace(description))] = benefit
		return nil
	}); err != nil {
		return report, err
	}
	since := now.AddDate(-creditLookbackYears, 0, 0).Unix()
	credits := map[string][]creditRow{}
	if err := eachRow(ctx, q, `SELECT t.account_key,t.id,t.posted,t.amount,t.description FROM transactions t
 JOIN card_links l ON l.account_key=t.account_key WHERE t.pending=0 AND t.posted>=? ORDER BY t.posted DESC,t.id`, []any{since}, func(r scanner) error {
		var c creditRow
		var raw string
		if err := r.Scan(&c.account, &c.id, &c.posted, &raw, &c.description); err != nil {
			return err
		}
		amount, err := decimal.Parse(raw)
		if err != nil || amount.IsNegative() || amount.IsZero() {
			return nil
		}
		c.amount = amount
		credits[c.account] = append(credits[c.account], c)
		return nil
	}); err != nil {
		return report, err
	}
	uses := map[string][]useRow{}
	if err := eachRow(ctx, q, "SELECT id,account_key,benefit,used_on,amount,note FROM card_benefit_uses WHERE used_on>=? ORDER BY used_on DESC,id DESC", []any{since}, func(r scanner) error {
		var u useRow
		var raw string
		if err := r.Scan(&u.id, &u.account, &u.benefit, &u.usedOn, &raw, &u.note); err != nil {
			return err
		}
		amount, err := decimal.Parse(raw)
		if err != nil {
			return nil
		}
		u.amount = amount
		uses[u.account] = append(uses[u.account], u)
		return nil
	}); err != nil {
		return report, err
	}

	owners := map[string]bool{}
	yearStart, yearEnd := benefitPeriod("annual", 1, now)
	for _, c := range all {
		if c.Owner != "" && !owners[c.Owner] {
			owners[c.Owner] = true
			report.Owners = append(report.Owners, c.Owner)
		}
		if owner != "" && !strings.EqualFold(c.Owner, owner) {
			continue
		}
		product, ok := cardProduct(c.Product)
		if !ok {
			product = CardProduct{ID: c.Product, Name: "Unknown card", Fee: "0"}
		}
		c.ProductName, c.DefaultFee = product.Name, product.Fee
		if c.Fee == "" {
			c.Fee = product.Fee
		}
		defs := cardDefs(product, custom[c.Account])
		names := map[string]CardBenefitDef{}
		for _, d := range defs {
			names[d.ID] = d
		}

		// Assign each credit to a benefit once, then reuse the matches for every period.
		type hit struct {
			benefit string
			posted  int64
			amount  decimal.Decimal
		}
		var hits []hit
		captured := decimal.Zero()
		for _, cr := range credits[c.Account] {
			benefit, matched := matchBenefit(cr.description, rules[c.Account], defs)
			if !matched {
				if looksLikeCredit(cr.description) && now.Sub(time.Unix(cr.posted, 0)) <= unsortedWindow {
					report.Unsorted = append(report.Unsorted, UnsortedCredit{Account: c.Account, CardName: c.ProductName + " •• " + lastDigits(c.Name), ID: cr.id, Posted: cr.posted, Amount: cr.amount.String(), Description: cr.description})
				}
				continue
			}
			d, known := names[benefit]
			if benefit == "" || !known {
				continue
			}
			hits = append(hits, hit{benefit, cr.posted, cr.amount})
			if d.Unit == "" && cr.posted >= yearStart.Unix() && cr.posted < yearEnd.Unix() {
				captured = captured.Add(cr.amount)
			}
			c.Recent = append(c.Recent, CardCredit{ID: cr.id, Benefit: benefit, BenefitName: d.Name, Posted: cr.posted, Amount: cr.amount.String(), Unit: unitOf(d), Description: cr.description})
		}
		for _, u := range uses[c.Account] {
			d, known := names[u.benefit]
			if !known {
				continue
			}
			hits = append(hits, hit{u.benefit, u.usedOn, u.amount})
			if d.Unit == "" && u.usedOn >= yearStart.Unix() && u.usedOn < yearEnd.Unix() {
				captured = captured.Add(u.amount)
			}
			c.Recent = append(c.Recent, CardCredit{Manual: true, ID: strconv.FormatInt(u.id, 10), Benefit: u.benefit, BenefitName: d.Name, Posted: u.usedOn, Amount: u.amount.String(), Unit: unitOf(d), Description: u.note})
		}
		sort.SliceStable(c.Recent, func(i, j int) bool { return c.Recent[i].Posted > c.Recent[j].Posted })
		if len(c.Recent) > 12 {
			c.Recent = c.Recent[:12]
		}
		if c.Recent == nil {
			c.Recent = []CardCredit{}
		}
		c.Captured = captured.String()

		c.Benefits = make([]CardBenefit, 0, len(defs))
		for _, d := range defs {
			s := settings[[2]string{c.Account, d.ID}]
			b := CardBenefit{ID: d.ID, Name: d.Name, Detail: d.Detail, Period: d.Period, Years: d.Years, Unit: unitOf(d), DefaultAmount: d.Amount, BaseAmount: d.Amount, Amount: d.Amount, Tracked: !s.hidden, Custom: strings.HasPrefix(d.ID, "custom-"), Patterns: d.Patterns}
			if b.Patterns == nil {
				b.Patterns = []string{}
			}
			if s.amount != nil {
				b.BaseAmount, b.Amount = *s.amount, *s.amount
			} else if d.Period == "monthly" && d.MonthAmounts[strconv.Itoa(int(now.Month()))] != "" {
				b.Amount = d.MonthAmounts[strconv.Itoa(int(now.Month()))]
			}
			var start, end time.Time
			if d.Period == "multiyear" {
				years := max(d.Years, 1)
				start, end = now.AddDate(-years, 0, 0), time.Time{}
			} else {
				start, end = benefitPeriod(d.Period, c.Anniversary, now)
			}
			used := decimal.Zero()
			var first int64
			for _, h := range hits {
				if h.benefit != d.ID {
					continue
				}
				b.LastUsed = max(b.LastUsed, h.posted)
				if h.posted >= start.Unix() && (end.IsZero() || h.posted < end.Unix()) {
					used = used.Add(h.amount)
					if first == 0 || h.posted < first {
						first = h.posted
					}
				}
			}
			if d.Period == "multiyear" && first != 0 {
				end = time.Unix(first, 0).UTC().AddDate(max(d.Years, 1), 0, 0)
			}
			b.Start = start.Unix()
			if !end.IsZero() {
				b.End = end.Unix()
			}
			b.Used = used.String()
			total, err := decimal.Parse(b.Amount)
			if err != nil {
				total = decimal.Zero()
			}
			remaining := total.Add(used.Neg())
			if remaining.IsNegative() {
				remaining = decimal.Zero()
			}
			b.Remaining = remaining.String()
			b.PartialHistory = len(d.Patterns) > 0 && (c.HistoryStart == 0 || c.HistoryStart > start.Unix())
			c.Benefits = append(c.Benefits, b)
		}
		report.Cards = append(report.Cards, c)
	}
	sort.SliceStable(report.Unsorted, func(i, j int) bool { return report.Unsorted[i].Posted > report.Unsorted[j].Posted })
	report.Summary = SummarizeCards(report.Cards, now)

	if err := eachRow(ctx, q, `SELECT a.key,a.name,a.institution FROM accounts a JOIN account_settings s ON s.account_key=a.key
 WHERE s.account_type='credit_card' AND a.key NOT IN (SELECT account_key FROM card_links) ORDER BY a.name COLLATE NOCASE,a.key`, nil, func(r scanner) error {
		var c CardCandidate
		if err := r.Scan(&c.Account, &c.Name, &c.Institution); err != nil {
			return err
		}
		c.Suggested = SuggestCardProduct(c.Name, c.Institution)
		report.Candidates = append(report.Candidates, c)
		return nil
	}); err != nil {
		return report, err
	}
	return report, nil
}

// SummarizeCards totals captured value and fees for the calendar year, and
// finds the unused dollar value in the benefits that reset next.
func SummarizeCards(cards []Card, now time.Time) CardSummary {
	s := CardSummary{Year: now.UTC().Year()}
	captured, fees, remaining := decimal.Zero(), decimal.Zero(), decimal.Zero()
	for _, c := range cards {
		if v, err := decimal.Parse(c.Captured); err == nil {
			captured = captured.Add(v)
		}
		if v, err := decimal.Parse(c.Fee); err == nil {
			fees = fees.Add(v)
		}
		for _, b := range c.Benefits {
			if b.Tracked && b.Unit == "usd" && b.End > 0 && (s.ResetsAt == 0 || b.End < s.ResetsAt) {
				s.ResetsAt = b.End
			}
		}
	}
	for _, c := range cards {
		for _, b := range c.Benefits {
			if !b.Tracked || b.Unit != "usd" || b.End != s.ResetsAt || b.Remaining == "0" {
				continue
			}
			if v, err := decimal.Parse(b.Remaining); err == nil {
				remaining = remaining.Add(v)
				s.Unused++
			}
		}
	}
	s.Captured, s.Fees, s.Remaining = captured.String(), fees.String(), remaining.String()
	return s
}

func unitOf(d CardBenefitDef) string {
	if d.Unit == "" {
		return "usd"
	}
	return d.Unit
}

var trailingDigits = regexp.MustCompile(`\((\d{4,5})\)\s*$`)

// lastDigits returns the card number suffix from names like "Platinum Card® (1006)".
func lastDigits(name string) string {
	if m := trailingDigits.FindStringSubmatch(name); m != nil {
		return m[1]
	}
	return name
}

type scanner interface{ Scan(...any) error }

func eachRow(ctx context.Context, q DBTX, query string, args []any, fn func(scanner) error) error {
	rows, err := q.QueryContext(ctx, query, args...)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		if err := fn(rows); err != nil {
			return err
		}
	}
	return rows.Err()
}

func cleanText(raw string, limit int, message string) (string, error) {
	s := strings.TrimSpace(raw)
	if utf8.RuneCountInString(s) > limit || strings.IndexFunc(s, unicode.IsControl) >= 0 {
		return "", &ValidationError{Message: message}
	}
	return s, nil
}

func linkedCard(ctx context.Context, q DBTX, account string) (CardProduct, []CardBenefitDef, error) {
	var productID string
	if err := q.QueryRowContext(ctx, "SELECT product FROM card_links WHERE account_key=?", account).Scan(&productID); err != nil {
		return CardProduct{}, nil, &NotFoundError{Message: "Set up this card first."}
	}
	product, _ := cardProduct(productID)
	var custom []CardBenefitDef
	err := eachRow(ctx, q, "SELECT id FROM card_custom_benefits WHERE account_key=?", []any{account}, func(r scanner) error {
		var id int64
		if err := r.Scan(&id); err != nil {
			return err
		}
		custom = append(custom, CardBenefitDef{ID: "custom-" + strconv.FormatInt(id, 10)})
		return nil
	})
	return product, cardDefs(product, custom), err
}

func requireBenefit(defs []CardBenefitDef, id string) (CardBenefitDef, error) {
	i := slices.IndexFunc(defs, func(d CardBenefitDef) bool { return d.ID == id })
	if i < 0 {
		return CardBenefitDef{}, &ValidationError{Message: "Choose a benefit on this card."}
	}
	return defs[i], nil
}

// CardLinkInput links an account to a catalog product.
type CardLinkInput struct {
	Account     string `json:"account"`
	Product     string `json:"product"`
	Owner       string `json:"owner"`
	Anniversary int    `json:"anniversary"`
	Fee         string `json:"fee"`
}

// LinkCard saves a card's product, owner, anniversary month and fee. An empty fee uses the catalog fee.
func LinkCard(ctx context.Context, q DBTX, in CardLinkInput) error {
	if _, ok := cardProduct(in.Product); !ok {
		return &ValidationError{Message: "Choose a card product."}
	}
	owner, err := cleanText(in.Owner, 40, "Use an owner label of 40 characters or fewer.")
	if err != nil {
		return err
	}
	if in.Anniversary == 0 {
		in.Anniversary = 1
	}
	if in.Anniversary < 1 || in.Anniversary > 12 {
		return &ValidationError{Message: "Choose the month your card renews."}
	}
	var fee any
	if f := strings.TrimPrefix(strings.TrimSpace(in.Fee), "$"); f != "" {
		if !benefitAmountPattern.MatchString(f) {
			return &ValidationError{Message: "Enter the annual fee as a dollar amount, such as 95."}
		}
		fee = f
	}
	res, err := q.ExecContext(ctx, `INSERT INTO card_links(account_key,product,owner,anniversary,fee) SELECT key,?,?,?,? FROM accounts WHERE key=?
 ON CONFLICT(account_key) DO UPDATE SET product=excluded.product,owner=excluded.owner,anniversary=excluded.anniversary,fee=excluded.fee`, in.Product, owner, in.Anniversary, fee, in.Account)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return &NotFoundError{Message: "That account no longer exists."}
	}
	return nil
}

// UnlinkCard stops tracking a card and removes its settings, custom benefits and logged uses.
func UnlinkCard(ctx context.Context, q DBTX, account string) error {
	_, err := q.ExecContext(ctx, "DELETE FROM card_links WHERE account_key=?", account)
	return err
}

// CardBenefitEdit changes a benefit's amount or hides it. An empty amount restores the default.
type CardBenefitEdit struct {
	Account string `json:"account"`
	Benefit string `json:"benefit"`
	Amount  string `json:"amount"`
	Hidden  bool   `json:"hidden"`
}

func SetCardBenefit(ctx context.Context, q DBTX, e CardBenefitEdit) error {
	_, defs, err := linkedCard(ctx, q, e.Account)
	if err != nil {
		return err
	}
	if _, err := requireBenefit(defs, e.Benefit); err != nil {
		return err
	}
	var amount any
	if a := strings.TrimPrefix(strings.TrimSpace(e.Amount), "$"); a != "" {
		if !benefitAmountPattern.MatchString(a) {
			return &ValidationError{Message: "Enter the amount as a number, such as 25."}
		}
		amount = a
	}
	_, err = q.ExecContext(ctx, "INSERT OR REPLACE INTO card_benefit_settings VALUES(?,?,?,?)", e.Account, e.Benefit, amount, e.Hidden)
	return err
}

// CustomBenefitInput adds a benefit that the catalog doesn't list.
type CustomBenefitInput struct {
	Account string `json:"account"`
	Name    string `json:"name"`
	Amount  string `json:"amount"`
	Period  string `json:"period"`
	Pattern string `json:"pattern"`
}

func AddCustomBenefit(ctx context.Context, q DBTX, in CustomBenefitInput) (string, error) {
	if _, _, err := linkedCard(ctx, q, in.Account); err != nil {
		return "", err
	}
	name, err := cleanText(in.Name, 60, "Use a name of 60 characters or fewer.")
	if err != nil {
		return "", err
	}
	if name == "" {
		return "", &ValidationError{Message: "Name the benefit."}
	}
	amount := strings.TrimPrefix(strings.TrimSpace(in.Amount), "$")
	if !benefitAmountPattern.MatchString(amount) || amount == "0" {
		return "", &ValidationError{Message: "Enter the amount as a number, such as 25."}
	}
	if !slices.Contains(CardPeriods, in.Period) {
		return "", &ValidationError{Message: "Choose how often the benefit resets."}
	}
	pattern, err := cleanText(in.Pattern, 60, "Use matching text of 60 characters or fewer.")
	if err != nil {
		return "", err
	}
	res, err := q.ExecContext(ctx, "INSERT INTO card_custom_benefits(account_key,name,amount,period,pattern) VALUES(?,?,?,?,?)", in.Account, name, amount, in.Period, pattern)
	if err != nil {
		return "", err
	}
	id, err := res.LastInsertId()
	return "custom-" + strconv.FormatInt(id, 10), err
}

// DeleteCustomBenefit removes a custom benefit and everything recorded against it.
func DeleteCustomBenefit(ctx context.Context, q DBTX, account, benefit string) error {
	id, err := strconv.ParseInt(strings.TrimPrefix(benefit, "custom-"), 10, 64)
	if err != nil || !strings.HasPrefix(benefit, "custom-") {
		return &ValidationError{Message: "Only custom benefits can be deleted. Turn off tracking for the others."}
	}
	for _, query := range []string{
		"DELETE FROM card_benefit_uses WHERE account_key=? AND benefit=?",
		"DELETE FROM card_benefit_settings WHERE account_key=? AND benefit=?",
		"DELETE FROM card_credit_rules WHERE account_key=? AND benefit=?",
	} {
		if _, err := q.ExecContext(ctx, query, account, benefit); err != nil {
			return err
		}
	}
	_, err = q.ExecContext(ctx, "DELETE FROM card_custom_benefits WHERE account_key=? AND id=?", account, id)
	return err
}

// BenefitUseInput logs a use that doesn't post a statement credit, such as Uber Cash.
type BenefitUseInput struct {
	Account string `json:"account"`
	Benefit string `json:"benefit"`
	Amount  string `json:"amount"`
	Date    string `json:"date"`
	Note    string `json:"note"`
}

func LogBenefitUse(ctx context.Context, q DBTX, in BenefitUseInput, now time.Time) (int64, error) {
	_, defs, err := linkedCard(ctx, q, in.Account)
	if err != nil {
		return 0, err
	}
	if _, err := requireBenefit(defs, in.Benefit); err != nil {
		return 0, err
	}
	amount := strings.TrimPrefix(strings.TrimSpace(in.Amount), "$")
	if !benefitAmountPattern.MatchString(amount) || amount == "0" {
		return 0, &ValidationError{Message: "Enter the amount you used, such as 15."}
	}
	day, err := time.Parse("2006-01-02", in.Date)
	if !datePattern.MatchString(in.Date) || err != nil || day.Year() < 2000 || day.After(now.UTC().Add(24*time.Hour)) {
		return 0, &ValidationError{Message: "Choose the date you used the benefit, today or earlier."}
	}
	note, err := cleanText(in.Note, 200, "Use a note of 200 characters or fewer.")
	if err != nil {
		return 0, err
	}
	res, err := q.ExecContext(ctx, "INSERT INTO card_benefit_uses(account_key,benefit,used_on,amount,note) VALUES(?,?,?,?,?)", in.Account, in.Benefit, day.Unix(), amount, note)
	if err != nil {
		return 0, err
	}
	return res.LastInsertId()
}

// DeleteBenefitUse removes a use that was logged by hand.
func DeleteBenefitUse(ctx context.Context, q DBTX, id int64) error {
	res, err := q.ExecContext(ctx, "DELETE FROM card_benefit_uses WHERE id=?", id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return &NotFoundError{Message: "That use was already removed."}
	}
	return nil
}

// CreditRuleInput assigns a statement credit's description to a benefit on
// one card. An empty benefit marks the description as not a benefit.
type CreditRuleInput struct {
	Account     string `json:"account"`
	Description string `json:"description"`
	Benefit     string `json:"benefit"`
}

func SetCreditRule(ctx context.Context, q DBTX, in CreditRuleInput) error {
	_, defs, err := linkedCard(ctx, q, in.Account)
	if err != nil {
		return err
	}
	description := strings.TrimSpace(in.Description)
	if description == "" || utf8.RuneCountInString(description) > 200 {
		return &ValidationError{Message: "Choose a credit to sort."}
	}
	if in.Benefit != "" {
		if _, err := requireBenefit(defs, in.Benefit); err != nil {
			return err
		}
	}
	_, err = q.ExecContext(ctx, "INSERT OR REPLACE INTO card_credit_rules VALUES(?,?,?)", in.Account, description, in.Benefit)
	if err != nil {
		return fmt.Errorf("save credit rule: %w", err)
	}
	return nil
}
