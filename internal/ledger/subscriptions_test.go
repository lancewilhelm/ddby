package ledger_test

import (
	"database/sql"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/lancewilhelm/ddby/internal/ledger"
)

var subscriptionNow = time.Date(2026, 4, 20, 0, 0, 0, 0, time.UTC)

// charges builds a ledger whose accounts are current as of subscriptionNow.
// Each entry is "account|date|amount|description".
func charges(t *testing.T, list ...string) *sql.DB {
	t.Helper()
	rows := []string{}
	for i, line := range list {
		f := strings.Split(line, "|")
		at, err := time.Parse(time.DateOnly, f[1])
		if err != nil {
			t.Fatal(err)
		}
		rows = append(rows, fmt.Sprintf("('%s','%d',%d,NULL,'%s','%s',0)", f[0], i+1, at.Unix(), f[2], f[3]))
	}
	d := fixture(t, strings.Join(rows, ","))
	if _, err := d.Exec("UPDATE accounts SET balance_date=?", subscriptionNow.Unix()); err != nil {
		t.Fatal(err)
	}
	return d
}

func subscriptions(t *testing.T, d *sql.DB) (ledger.SubscriptionReport, map[string]ledger.Subscription) {
	t.Helper()
	report, err := ledger.Subscriptions(t.Context(), d, subscriptionNow)
	if err != nil {
		t.Fatal(err)
	}
	byKey := map[string]ledger.Subscription{}
	for _, s := range report.Subscriptions {
		byKey[s.Merchant+" "+s.Amount] = s
	}
	return report, byKey
}

func TestSubscriptionDetection(t *testing.T) {
	d := charges(t,
		// Two plans at one service, the first with a price change.
		"a|2026-03-02|-13.99|GOOGLE *YOUTUBEPREMI 1", "a|2026-03-04|-8.99|GOOGLE *YOUTUBEPREMI 2",
		"a|2026-04-02|-15.99|GOOGLE *YOUTUBEPREMI 3", "a|2026-04-04|-8.99|GOOGLE *YOUTUBEPREMI 4",
		// A new code on each charge still makes one series.
		"a|2026-03-10|-11.99|Spotify P490F43D25 New York", "a|2026-04-10|-11.99|Spotify P51AAB0C77 New York",
		// Unknown merchants need a pattern.
		"a|2026-03-15|-30|Corner Gym", "a|2026-04-15|-30|Corner Gym",
		"a|2026-02-15|-12|Window Club", "a|2026-03-01|-12|Window Club", "a|2026-03-15|-12|Window Club", "a|2026-03-29|-12|Window Club", "a|2026-04-12|-12|Window Club",
		"a|2026-04-12|-55|Hardware Store",
		// The same sandwich a month apart, with another visit between.
		"a|2026-03-14|-11.09|Sandwich Bar", "a|2026-03-20|-40|Sandwich Bar", "a|2026-04-14|-11.09|Sandwich Bar",
		"a|2026-03-15|-500|Card Payment", "a|2026-04-15|-500|Card Payment",
		"a|2026-04-05|-95|RENEWAL MEMBERSHIP FEE",
		// One charge: a recent one, an old one that may be yearly, and one too old to matter.
		"c|2026-04-15|-20|NETFLIX.COM", "a|2026-01-05|-99|Archery Membership", "a|2025-01-05|-20|HULU",
		// A regular charge that stopped.
		"a|2025-11-01|-7|Old Service", "a|2025-12-01|-7|Old Service", "a|2026-01-01|-7|Old Service",
	)
	report, got := subscriptions(t, d)
	want := map[string]struct {
		reason, cadence, yearly, previous string
		guessed, active                   bool
	}{
		"YouTube Premium 15.99": {"service", "Monthly", "191.88", "13.99", false, true},
		"YouTube Premium 8.99":  {"repeat", "Monthly", "107.88", "", false, true},
		"Spotify 11.99":         {"repeat", "Monthly", "143.88", "", false, true},
		"CORNER GYM 30":         {"repeat", "Monthly", "360", "", false, true},
		"WINDOW CLUB 12":        {"regular", "Every two weeks", "312", "", false, true},
		"Netflix 20":            {"service", "Monthly", "240", "", true, true},
		"ARCHERY MEMBERSHIP 99": {"service", "Monthly", "1188", "", true, false},
	}
	for key, w := range want {
		s, ok := got[key]
		if !ok {
			t.Errorf("missing %s", key)
			continue
		}
		if s.Reason != w.reason || s.Cadence != w.cadence || s.Yearly != w.yearly || s.Previous != w.previous || s.CadenceGuessed != w.guessed || s.Active != w.active || s.Status != "possible" {
			t.Errorf("%s: %+v", key, s)
		}
	}
	if len(got) != len(want) {
		t.Errorf("unexpected series: %+v", got)
	}
	if len(report.Totals) != 2 || report.Totals[0].Currency != "EUR" || report.Totals[0].PossibleYearly != "240" || report.Totals[1].PossibleYearly != "1115.64" || report.Totals[1].ConfirmedYearly != "0" {
		t.Errorf("%+v", report.Totals)
	}
}

func TestSubscriptionDecisions(t *testing.T) {
	ctx := t.Context()
	d := charges(t,
		"a|2026-03-10|-5|Corner Gym", "a|2026-04-10|-5|Corner Gym",
		"a|2026-04-01|-60|Alarm Company", "b|2026-04-01|40|Refund")
	set := func(in ledger.SubscriptionInput) {
		t.Helper()
		if err := ledger.SetSubscription(ctx, d, in); err != nil {
			t.Fatal(err)
		}
	}
	for _, bad := range []ledger.SubscriptionInput{
		{Account: "a", ID: "1", Status: "maybe"},
		{Account: "a", ID: "1", Status: "confirmed", Cadence: "Hourly"},
		{Account: "a", ID: "99", Status: "confirmed"},
		{Account: "b", ID: "4", Status: "confirmed"},
	} {
		if ledger.SetSubscription(ctx, d, bad) == nil {
			t.Fatal("accepted", bad)
		}
	}
	// A charge that detection skips can still be added, with its real cadence.
	set(ledger.SubscriptionInput{Account: "a", ID: "3", Status: "confirmed", Cadence: "Yearly"})
	set(ledger.SubscriptionInput{Account: "a", ID: "1", Status: "confirmed"})
	report, got := subscriptions(t, d)
	if s := got["ALARM COMPANY 60"]; s.Reason != "manual" || s.Yearly != "60" || s.CadenceGuessed || time.Unix(s.Next, 0).UTC().Format(time.DateOnly) != "2027-04-01" {
		t.Fatalf("%+v", s)
	}
	if report.Totals[0].ConfirmedYearly != "120" {
		t.Fatalf("%+v", report.Totals)
	}
	// The decision follows the series when the next charge arrives at a new price.
	if _, err := d.Exec("INSERT INTO transactions VALUES('a','5',?,NULL,'-6','Corner Gym',0)", time.Date(2026, 5, 10, 0, 0, 0, 0, time.UTC).Unix()); err != nil {
		t.Fatal(err)
	}
	if _, got = subscriptions(t, d); got["CORNER GYM 6"].Status != "confirmed" || got["CORNER GYM 6"].Previous != "5" {
		t.Fatalf("%+v", got)
	}
	// Any charge in the series replaces or clears the decision.
	set(ledger.SubscriptionInput{Account: "a", ID: "5", Status: "dismissed"})
	report, got = subscriptions(t, d)
	if got["CORNER GYM 6"].Status != "dismissed" || report.Totals[0].ConfirmedYearly != "60" {
		t.Fatalf("%+v", report)
	}
	set(ledger.SubscriptionInput{Account: "a", ID: "2"})
	if _, got = subscriptions(t, d); got["CORNER GYM 6"].Status != "possible" {
		t.Fatalf("%+v", got)
	}
}

// Without fresh data, a missing charge says nothing about the subscription.
func TestSubscriptionStaleAccount(t *testing.T) {
	d := charges(t, "a|2026-01-31|-5|NETFLIX", "a|2026-02-28|-5|NETFLIX")
	if _, got := subscriptions(t, d); len(got) != 0 {
		t.Fatalf("a stopped series should not need review: %+v", got)
	}
	if err := ledger.SetSubscription(t.Context(), d, ledger.SubscriptionInput{Account: "a", ID: "1", Status: "confirmed"}); err != nil {
		t.Fatal(err)
	}
	if _, got := subscriptions(t, d); got["Netflix 5"].Active {
		t.Fatal("a confirmed subscription with a missed charge should be inactive")
	}
	if _, err := d.Exec("UPDATE accounts SET balance_date=?", time.Date(2026, 3, 5, 0, 0, 0, 0, time.UTC).Unix()); err != nil {
		t.Fatal(err)
	}
	if _, got := subscriptions(t, d); !got["Netflix 5"].Active {
		t.Fatal("a stale account should keep its subscriptions active")
	}
}

func TestSubscriptionSplit(t *testing.T) {
	d := charges(t, "a|2026-04-10|-20|NETFLIX.COM")
	if err := ledger.SaveSplit(t.Context(), d, ledger.Split{Account: "a", ID: "1", Parts: []ledger.Part{{Category: "Entertainment", Amount: "15"}, {Category: "Family", Amount: "5"}}}); err != nil {
		t.Fatal(err)
	}
	if _, got := subscriptions(t, d); len(got) != 1 || got["Netflix 20"].Charges != 1 {
		t.Fatalf("%+v", got)
	}
}
