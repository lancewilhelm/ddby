package ledger_test

import (
	"database/sql"
	"errors"
	"testing"
	"time"

	"github.com/lancewilhelm/ddby/internal/db"
	"github.com/lancewilhelm/ddby/internal/ledger"
)

func unix(s string) int64 {
	t, err := time.Parse("2006-01-02", s)
	if err != nil {
		panic(err)
	}
	return t.Unix()
}

func benefit(t *testing.T, c ledger.Card, id string) ledger.CardBenefit {
	t.Helper()
	for _, b := range c.Benefits {
		if b.ID == id {
			return b
		}
	}
	t.Fatalf("card %s has no benefit %s", c.Account, id)
	return ledger.CardBenefit{}
}

func cardFixture(t *testing.T) (*sql.DB, func(owner string) ledger.CardReport) {
	t.Helper()
	d, _, err := db.Open(t.Context(), ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { d.Close() })
	_, err = d.Exec(`INSERT INTO accounts VALUES
 ('plat','Platinum Card® (1006)','American Express Amex L1','USD','-100',NULL,1),
 ('gold','American Express Gold Card (1009)','American Express Amex L2','USD','-50',NULL,1),
 ('usaa','USAA REWARDS VISA (2041)','USAA','USD','-5',NULL,1),
 ('chk','Checking','Bank','USD','900',NULL,1);
 INSERT INTO account_settings(account_key,account_type) VALUES ('plat','credit_card'),('gold','credit_card'),('usaa','credit_card'),('chk','checking');
 INSERT INTO transactions VALUES
 ('plat','1',?,NULL,'13.99','Platinum Digital Entertainment Credit',0),
 ('plat','2',?,NULL,'8.99','Platinum Digital Entertainment Credit',0),
 ('plat','3',?,NULL,'100.00','Platinum Resy Credit',0),
 ('plat','4',?,NULL,'-250.00','HOTEL BOOKING',0),
 ('plat','5',?,NULL,'12.95','AMEX STATEMENT CREDIT',0),
 ('plat','6',?,NULL,'500.00','PAYMENT RECEIVED - THANK YOU',0),
 ('plat','7',?,NULL,'25.00','Platinum Digital Entertainment Credit',1),
 ('gold','1',?,NULL,'50.00','AMEX RESY CREDIT',0)`,
		unix("2026-12-03"), unix("2026-11-20"), unix("2026-10-25"), unix("2026-12-01"), unix("2026-11-30"), unix("2026-12-05"), unix("2026-12-10"), unix("2026-10-27"))
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 12, 16, 15, 0, 0, 0, time.UTC)
	load := func(owner string) ledger.CardReport {
		t.Helper()
		r, err := ledger.CardBenefits(t.Context(), d, owner, now)
		if err != nil {
			t.Fatal(err)
		}
		return r
	}
	ctx := t.Context()
	r := load("")
	if len(r.Cards) != 0 || len(r.Candidates) != 3 {
		t.Fatalf("before linking: %d cards, candidates %+v", len(r.Cards), r.Candidates)
	}
	if r.Candidates[0].Suggested != "amex-gold" || r.Candidates[1].Suggested != "amex-platinum" || r.Candidates[2].Suggested != "" {
		t.Fatalf("suggestions %+v", r.Candidates)
	}
	if err := ledger.LinkCard(ctx, d, ledger.CardLinkInput{Account: "plat", Product: "amex-platinum", Owner: " Lance ", Anniversary: 3}); err != nil {
		t.Fatal(err)
	}
	if err := ledger.LinkCard(ctx, d, ledger.CardLinkInput{Account: "gold", Product: "amex-gold", Owner: "Partner", Fee: "$300"}); err != nil {
		t.Fatal(err)
	}
	var validation *ledger.ValidationError
	if err := ledger.LinkCard(ctx, d, ledger.CardLinkInput{Account: "usaa", Product: "nope"}); !errors.As(err, &validation) {
		t.Fatalf("unknown product: %v", err)
	}
	var notFound *ledger.NotFoundError
	if err := ledger.LinkCard(ctx, d, ledger.CardLinkInput{Account: "missing", Product: "custom"}); !errors.As(err, &notFound) {
		t.Fatalf("missing account: %v", err)
	}
	return d, load
}

func TestCardBenefitProgress(t *testing.T) {
	_, load := cardFixture(t)
	r := load("")
	if len(r.Cards) != 2 || len(r.Candidates) != 1 || r.Owners[0] != "Lance" || r.Owners[1] != "Partner" {
		t.Fatalf("linked report: %d cards, %d candidates, owners %v", len(r.Cards), len(r.Candidates), r.Owners)
	}
	plat := r.Cards[0]
	if plat.Account != "plat" || plat.Owner != "Lance" || plat.Fee != "895" || plat.ProductName != "Amex Platinum" {
		t.Fatalf("platinum card %+v", plat)
	}
	// Only the posted December credit counts this month; the pending one is ignored.
	if de := benefit(t, plat, "digital-entertainment"); de.Used != "13.99" || de.Remaining != "11.01" || de.End != unix("2027-01-01") || de.LastUsed != unix("2026-12-03") {
		t.Fatalf("digital entertainment %+v", de)
	}
	if resy := benefit(t, plat, "resy"); resy.Used != "100" || resy.Remaining != "0" || resy.Start != unix("2026-10-01") {
		t.Fatalf("resy %+v", resy)
	}
	// December raises Uber Cash to $35.
	if uber := benefit(t, plat, "uber-cash"); uber.Amount != "35" || uber.BaseAmount != "15" || uber.PartialHistory {
		t.Fatalf("uber cash %+v", uber)
	}
	if airline := benefit(t, plat, "airline-fee"); !airline.PartialHistory {
		t.Fatalf("airline fee should note the short history: %+v", airline)
	}
	if ge := benefit(t, plat, "global-entry"); ge.End != 0 || ge.Used != "0" {
		t.Fatalf("unused global entry %+v", ge)
	}
	if plat.Captured != "122.98" {
		t.Fatalf("captured %s", plat.Captured)
	}
	gold := r.Cards[1]
	if gold.Fee != "300" || gold.DefaultFee != "325" || benefit(t, gold, "resy").Used != "50" {
		t.Fatalf("gold %+v", gold)
	}
	if len(r.Unsorted) != 1 || r.Unsorted[0].Description != "AMEX STATEMENT CREDIT" || r.Unsorted[0].CardName != "Amex Platinum •• 1006" {
		t.Fatalf("unsorted %+v", r.Unsorted)
	}
	if r.Summary.Fees != "1195" || r.Summary.Captured != "172.98" || r.Summary.ResetsAt != unix("2027-01-01") {
		t.Fatalf("summary %+v", r.Summary)
	}
	if only := load("partner"); len(only.Cards) != 1 || only.Cards[0].Account != "gold" || len(only.Owners) != 2 {
		t.Fatalf("owner filter %+v", only)
	}
}

func TestCardBenefitEdits(t *testing.T) {
	d, load := cardFixture(t)
	ctx := t.Context()
	now := time.Date(2026, 12, 16, 15, 0, 0, 0, time.UTC)
	var validation *ledger.ValidationError

	// Sorting a credit teaches DDBY the description for that card.
	if err := ledger.SetCreditRule(ctx, d, ledger.CreditRuleInput{Account: "plat", Description: "AMEX STATEMENT CREDIT", Benefit: "walmart-plus"}); err != nil {
		t.Fatal(err)
	}
	if err := ledger.SetCreditRule(ctx, d, ledger.CreditRuleInput{Account: "plat", Description: "x", Benefit: "nope"}); !errors.As(err, &validation) {
		t.Fatalf("unknown benefit: %v", err)
	}
	r := load("")
	if len(r.Unsorted) != 0 || benefit(t, r.Cards[0], "walmart-plus").Used != "0" {
		t.Fatalf("November credit should not count in December: %+v", r.Unsorted)
	}
	if got := r.Cards[0].Recent[1]; got.Benefit != "walmart-plus" || got.Amount != "12.95" {
		t.Fatalf("recent %+v", r.Cards[0].Recent)
	}

	if _, err := ledger.LogBenefitUse(ctx, d, ledger.BenefitUseInput{Account: "plat", Benefit: "uber-cash", Amount: "$15", Date: "2026-12-04", Note: "Lunch"}, now); err != nil {
		t.Fatal(err)
	}
	if _, err := ledger.LogBenefitUse(ctx, d, ledger.BenefitUseInput{Account: "plat", Benefit: "uber-cash", Amount: "15", Date: "2026-12-20"}, now); !errors.As(err, &validation) {
		t.Fatalf("future use: %v", err)
	}
	if _, err := ledger.LogBenefitUse(ctx, d, ledger.BenefitUseInput{Account: "usaa", Benefit: "uber-cash", Amount: "15", Date: "2026-12-04"}, now); err == nil {
		t.Fatal("logged a use on an unlinked card")
	}
	if err := ledger.SetCardBenefit(ctx, d, ledger.CardBenefitEdit{Account: "plat", Benefit: "digital-entertainment", Amount: "20"}); err != nil {
		t.Fatal(err)
	}
	if err := ledger.SetCardBenefit(ctx, d, ledger.CardBenefitEdit{Account: "plat", Benefit: "equinox", Hidden: true}); err != nil {
		t.Fatal(err)
	}
	id, err := ledger.AddCustomBenefit(ctx, d, ledger.CustomBenefitInput{Account: "plat", Name: "Hotel booking credit", Amount: "250", Period: "annual", Pattern: "hotel booking"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := ledger.AddCustomBenefit(ctx, d, ledger.CustomBenefitInput{Account: "plat", Name: "X", Amount: "1", Period: "weekly"}); !errors.As(err, &validation) {
		t.Fatalf("bad period: %v", err)
	}
	r = load("")
	plat := r.Cards[0]
	if b := benefit(t, plat, "uber-cash"); b.Used != "15" || b.Remaining != "20" {
		t.Fatalf("uber cash after logging %+v", b)
	}
	if b := benefit(t, plat, "digital-entertainment"); b.Amount != "20" || b.DefaultAmount != "25" || b.Remaining != "6.01" {
		t.Fatalf("overridden amount %+v", b)
	}
	if b := benefit(t, plat, "equinox"); b.Tracked {
		t.Fatalf("equinox should be hidden %+v", b)
	}
	// Custom patterns only match credits, so the $250 purchase doesn't count.
	if b := benefit(t, plat, id); !b.Custom || b.Used != "0" || b.Amount != "250" {
		t.Fatalf("custom benefit %+v", b)
	}
	if plat.Captured != "150.93" { // 122.98 matched + 12.95 sorted + 15 logged
		t.Fatalf("captured with manual use: %s", plat.Captured)
	}
	if plat.Recent[0].Posted != unix("2026-12-04") || !plat.Recent[0].Manual {
		t.Fatalf("recent should start with the logged use: %+v", plat.Recent[0])
	}

	if err := ledger.DeleteCustomBenefit(ctx, d, "plat", "resy"); !errors.As(err, &validation) {
		t.Fatalf("deleted a catalog benefit: %v", err)
	}
	if err := ledger.DeleteCustomBenefit(ctx, d, "plat", id); err != nil {
		t.Fatal(err)
	}
	if err := ledger.UnlinkCard(ctx, d, "plat"); err != nil {
		t.Fatal(err)
	}
	var left int
	if err := d.QueryRow("SELECT (SELECT count(*) FROM card_benefit_uses)+(SELECT count(*) FROM card_benefit_settings)+(SELECT count(*) FROM card_credit_rules)+(SELECT count(*) FROM card_custom_benefits)").Scan(&left); err != nil || left != 0 {
		t.Fatalf("unlinking left %d rows (%v)", left, err)
	}
}
