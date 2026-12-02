package ledger_test

import (
	"context"
	"database/sql"
	"strings"
	"testing"
	"time"

	"github.com/lancewilhelm/ddby/internal/db"
	"github.com/lancewilhelm/ddby/internal/ledger"
	"github.com/lancewilhelm/ddby/internal/simplefin"
)

func openMemDB(t *testing.T) *sql.DB {
	t.Helper()
	sqlDB, _, err := db.Open(context.Background(), ":memory:")
	if err != nil {
		t.Fatalf("open memory db: %v", err)
	}
	t.Cleanup(func() { _ = sqlDB.Close() })
	return sqlDB
}

func strPtr(s string) *string { return &s }
func boolPtr(b bool) *bool    { return &b }
func f64Ptr(v float64) *float64 {
	return &v
}

func insertAccount(t *testing.T, sqlDB *sql.DB, key, balance, currency string) {
	t.Helper()
	if currency == "" {
		currency = "USD"
	}
	if _, err := sqlDB.Exec("INSERT INTO accounts VALUES (?, ?, 'Bank', ?, ?, NULL, 100)", key, key, currency, balance); err != nil {
		t.Fatalf("insert account %q: %v", key, err)
	}
}

func applySettings(t *testing.T, sqlDB *sql.DB, key, accountType string, signMode, override *string, included bool) error {
	t.Helper()
	return ledger.UpdateAccountSettings(context.Background(), sqlDB, ledger.AccountSettingsInput{
		AccountKey:      key,
		AccountType:     accountType,
		SignMode:        signMode,
		BalanceOverride: override,
		Included:        boolPtr(included),
	})
}

func findGroup(groups []ledger.NetWorthGroup, currency string) *ledger.NetWorthGroup {
	for i := range groups {
		if groups[i].Currency == currency {
			return &groups[i]
		}
	}
	return nil
}

func TestNetWorthCalculationsAndOverrides(t *testing.T) {
	sqlDB := openMemDB(t)
	ctx := context.Background()

	insertAccount(t, sqlDB, "checking", "1200.20", "USD")
	insertAccount(t, sqlDB, "card", "300.10", "USD")
	insertAccount(t, sqlDB, "investing", "1.00", "USD")
	insertAccount(t, sqlDB, "foreign", "90.55", "EUR")
	insertAccount(t, sqlDB, "unknown", "999", "USD")
	insertAccount(t, sqlDB, "excluded", "111", "USD")

	if err := applySettings(t, sqlDB, "checking", "checking", strPtr("as_reported"), nil, true); err != nil {
		t.Fatal(err)
	}
	if err := applySettings(t, sqlDB, "card", "credit_card", strPtr("inverted"), nil, true); err != nil {
		t.Fatal(err)
	}
	if err := applySettings(t, sqlDB, "investing", "investment", strPtr("as_reported"), strPtr("1300.05"), true); err != nil {
		t.Fatal(err)
	}
	if err := applySettings(t, sqlDB, "foreign", "savings", strPtr("as_reported"), nil, true); err != nil {
		t.Fatal(err)
	}
	if err := applySettings(t, sqlDB, "excluded", "credit_card", nil, nil, false); err != nil {
		t.Fatal(err)
	}

	accounts, err := ledger.ListAccounts(ctx, sqlDB)
	if err != nil {
		t.Fatal(err)
	}
	totals := ledger.CalculateNetWorth(accounts)
	usd := findGroup(totals.Groups, "USD")
	if usd == nil {
		t.Fatal("missing USD group")
	}
	if usd.Assets != "2500.25" || usd.Liabilities != "-300.1" || usd.NetWorth != "2200.15" {
		t.Fatalf("USD totals = %+v, want assets=2500.25 liabilities=-300.1 netWorth=2200.15", usd)
	}
	eur := findGroup(totals.Groups, "EUR")
	if eur == nil || eur.NetWorth != "90.55" {
		t.Fatalf("EUR totals = %+v, want netWorth=90.55", eur)
	}
	if totals.Included != 4 || totals.Unclassified != 1 || totals.Excluded != 1 {
		t.Fatalf("counts = included:%d unclassified:%d excluded:%d, want 4/1/1", totals.Included, totals.Unclassified, totals.Excluded)
	}

	if err := applySettings(t, sqlDB, "card", "credit_card", strPtr("inverted"), strPtr("25.00"), true); err != nil {
		t.Fatal(err)
	}
	accounts, _ = ledger.ListAccounts(ctx, sqlDB)
	if got := findGroup(ledger.CalculateNetWorth(accounts).Groups, "USD").NetWorth; got != "2525.25" {
		t.Fatalf("netWorth with override = %q, want 2525.25", got)
	}
}

func TestSettingsSurviveProviderRefreshAndRejectInvalid(t *testing.T) {
	sqlDB := openMemDB(t)
	ctx := context.Background()

	data := &simplefin.AccountSet{
		Accounts: []simplefin.RawAccount{{
			ID:          strPtr("a"),
			Name:        strPtr("Account"),
			Org:         &simplefin.Org{Domain: "bank"},
			Currency:    strPtr("USD"),
			Balance:     strPtr("25.00"),
			BalanceDate: f64Ptr(100),
		}},
	}
	if err := simplefin.SaveImport(ctx, sqlDB, data, 1, 2, "sync", simplefin.SaveOptions{RecordRange: true}); err != nil {
		t.Fatal(err)
	}
	accounts, _ := ledger.ListAccounts(ctx, sqlDB)
	key := accounts[0].Key

	if err := applySettings(t, sqlDB, key, "credit_card", nil, nil, true); err == nil || !strings.Contains(err.Error(), "interpreted") {
		t.Fatalf("expected interpreted error, got %v", err)
	}
	if err := applySettings(t, sqlDB, key, "investment", strPtr("as_reported"), strPtr("12xyz"), true); err == nil || !strings.Contains(err.Error(), "valid manual balance") {
		t.Fatalf("expected valid manual balance error, got %v", err)
	}

	if err := applySettings(t, sqlDB, key, "investment", strPtr("as_reported"), strPtr("50.00"), true); err != nil {
		t.Fatal(err)
	}
	data.Accounts[0].Balance = strPtr("30.00")
	data.Accounts[0].BalanceDate = f64Ptr(101)
	if err := simplefin.SaveImport(ctx, sqlDB, data, 2, 3, "sync", simplefin.SaveOptions{RecordRange: true}); err != nil {
		t.Fatal(err)
	}

	accounts, _ = ledger.ListAccounts(ctx, sqlDB)
	acc := accounts[0]
	if acc.Balance != "30.00" || acc.BalanceOverride == nil || *acc.BalanceOverride != "50.00" {
		t.Fatalf("account after refresh = %+v", acc)
	}
	if got := ledger.CalculateNetWorth([]ledger.Account{acc}).Groups[0].NetWorth; got != "50" {
		t.Fatalf("netWorth = %q, want 50", got)
	}

	if err := applySettings(t, sqlDB, key, "investment", strPtr("as_reported"), nil, true); err != nil {
		t.Fatal(err)
	}
	accounts, _ = ledger.ListAccounts(ctx, sqlDB)
	if got := ledger.CalculateNetWorth(accounts).Groups[0].NetWorth; got != "30" {
		t.Fatalf("netWorth after clearing override = %q, want 30", got)
	}
}

func TestCreditBalancesOverdraftsAndInvalidBalances(t *testing.T) {
	sqlDB := openMemDB(t)
	ctx := context.Background()

	insertAccount(t, sqlDB, "credit", "-5.25", "USD")
	insertAccount(t, sqlDB, "overdraft", "-10.10", "USD")
	insertAccount(t, sqlDB, "invalid", "not-a-number", "USD")

	_ = applySettings(t, sqlDB, "credit", "credit_card", strPtr("inverted"), nil, true)
	_ = applySettings(t, sqlDB, "overdraft", "checking", strPtr("as_reported"), nil, true)
	_ = applySettings(t, sqlDB, "invalid", "investment", strPtr("as_reported"), nil, true)

	accounts, _ := ledger.ListAccounts(ctx, sqlDB)
	total := ledger.CalculateNetWorth(accounts)
	g := total.Groups[0]
	if g.Assets != "5.25" || g.Liabilities != "-10.1" || g.NetWorth != "-4.85" {
		t.Fatalf("group = %+v, want 5.25 / -10.1 / -4.85", g)
	}
	if total.Invalid != 1 {
		t.Fatalf("invalid = %d, want 1", total.Invalid)
	}
}

func TestManualAccountsCRUDAndSimpleFINCoexistence(t *testing.T) {
	sqlDB := openMemDB(t)
	ctx := context.Background()

	input := ledger.ManualAccountInput{
		Name:        strPtr("Net liquidation"),
		Institution: strPtr("tastytrade"),
		Currency:    strPtr("USD"),
		Balance:     strPtr("1234.56"),
		AccountType: "investment",
		Included:    boolPtr(true),
	}
	key, err := ledger.CreateManualAccount(ctx, sqlDB, input, 100)
	if err != nil {
		t.Fatal(err)
	}
	accounts, _ := ledger.ListAccounts(ctx, sqlDB)
	if len(accounts) != 1 || accounts[0].Source != "manual" {
		t.Fatalf("accounts = %+v", accounts)
	}
	if got := ledger.CalculateNetWorth(accounts).Groups[0].NetWorth; got != "1234.56" {
		t.Fatalf("netWorth = %q, want 1234.56", got)
	}

	data := &simplefin.AccountSet{
		Accounts: []simplefin.RawAccount{{
			ID:          strPtr("a"),
			Name:        strPtr("Provider account"),
			Org:         &simplefin.Org{Domain: "bank"},
			Currency:    strPtr("USD"),
			Balance:     strPtr("25.00"),
			BalanceDate: f64Ptr(101),
		}},
	}
	if err := simplefin.SaveImport(ctx, sqlDB, data, 1, 2, "sync", simplefin.SaveOptions{RecordRange: true}); err != nil {
		t.Fatal(err)
	}

	update := input
	update.AccountKey = key
	update.Balance = strPtr("1300.00")
	if err := ledger.UpdateManualAccount(ctx, sqlDB, update, 102); err != nil {
		t.Fatal(err)
	}

	accounts, _ = ledger.ListAccounts(ctx, sqlDB)
	var manualAcc *ledger.Account
	for i := range accounts {
		if accounts[i].Key == key {
			manualAcc = &accounts[i]
		}
	}
	if manualAcc == nil || manualAcc.Balance != "1300.00" || manualAcc.BalanceDate != 102 {
		t.Fatalf("updated manual account = %+v", manualAcc)
	}
	if got := ledger.CalculateNetWorth(accounts).Groups[0].NetWorth; got != "1300" {
		t.Fatalf("netWorth = %q, want 1300", got)
	}

	if err := ledger.DeleteManualAccount(ctx, sqlDB, key); err != nil {
		t.Fatal(err)
	}
	accounts, _ = ledger.ListAccounts(ctx, sqlDB)
	if len(accounts) != 1 || accounts[0].Source != "simplefin" {
		t.Fatalf("accounts after delete = %+v", accounts)
	}
}

func TestManualAccountValidationAndImportedProtection(t *testing.T) {
	sqlDB := openMemDB(t)
	ctx := context.Background()

	base := ledger.ManualAccountInput{
		Name:        strPtr("Savings"),
		Institution: strPtr(""),
		Currency:    strPtr("USD"),
		Balance:     strPtr("50"),
		AccountType: "savings",
		Included:    boolPtr(true),
	}
	badName := base
	badName.Name = strPtr(" ")
	if _, err := ledger.CreateManualAccount(ctx, sqlDB, badName, 100); err == nil || !strings.Contains(err.Error(), "account name") {
		t.Fatalf("expected account name error, got %v", err)
	}
	badCurr := base
	badCurr.Currency = strPtr("US")
	if _, err := ledger.CreateManualAccount(ctx, sqlDB, badCurr, 100); err == nil || !strings.Contains(err.Error(), "currency") {
		t.Fatalf("expected currency error, got %v", err)
	}
	badBal := base
	badBal.Balance = strPtr("oops")
	if _, err := ledger.CreateManualAccount(ctx, sqlDB, badBal, 100); err == nil || !strings.Contains(err.Error(), "balance") {
		t.Fatalf("expected balance error, got %v", err)
	}
	badType := base
	badType.AccountType = "unclassified"
	if _, err := ledger.CreateManualAccount(ctx, sqlDB, badType, 100); err == nil || !strings.Contains(err.Error(), "account type") {
		t.Fatalf("expected account type error, got %v", err)
	}

	accounts, _ := ledger.ListAccounts(ctx, sqlDB)
	if len(accounts) != 0 {
		t.Fatalf("expected 0 accounts, got %d", len(accounts))
	}

	insertAccount(t, sqlDB, "imported", "10", "USD")
	editImported := base
	editImported.AccountKey = "imported"
	if err := ledger.UpdateManualAccount(ctx, sqlDB, editImported, 100); err == nil || !strings.Contains(err.Error(), "not found") {
		t.Fatalf("expected not found error, got %v", err)
	}
	if err := ledger.DeleteManualAccount(ctx, sqlDB, "imported"); err == nil || !strings.Contains(err.Error(), "not found") {
		t.Fatalf("expected not found error, got %v", err)
	}
}

func TestManualAccountWithTransactionsCannotBeDeleted(t *testing.T) {
	sqlDB := openMemDB(t)
	ctx := context.Background()

	key, err := ledger.CreateManualAccount(ctx, sqlDB, ledger.ManualAccountInput{
		Name:        strPtr("Manual"),
		Institution: strPtr(""),
		Currency:    strPtr("USD"),
		Balance:     strPtr("10"),
		AccountType: "checking",
		Included:    boolPtr(true),
	}, 100)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := sqlDB.Exec("INSERT INTO transactions (account_key, id, posted, transacted_at, amount, description) VALUES (?, 't1', 100, NULL, '-1', 'Example')", key); err != nil {
		t.Fatal(err)
	}
	if err := ledger.DeleteManualAccount(ctx, sqlDB, key); err == nil || !strings.Contains(err.Error(), "has transactions") {
		t.Fatalf("expected has transactions error, got %v", err)
	}
	count, _ := ledger.CountTransactions(ctx, sqlDB)
	if count != 1 {
		t.Fatalf("transaction count = %d, want 1", count)
	}
}

func TestNetWorthHistoryLifecycleAndRollback(t *testing.T) {
	sqlDB := openMemDB(t)
	ctx := context.Background()

	insertAccount(t, sqlDB, "a", "100.00", "USD")
	if _, err := sqlDB.Exec("INSERT INTO account_settings VALUES ('a', 'checking', 1, 'as_reported', NULL)"); err != nil {
		t.Fatal(err)
	}
	before := time.Now().UnixMilli()
	if err := ledger.InitializeNetWorthHistory(ctx, sqlDB); err != nil {
		t.Fatal(err)
	}
	if err := ledger.InitializeNetWorthHistory(ctx, sqlDB); err != nil {
		t.Fatal(err)
	}
	history, err := ledger.ListNetWorthHistory(ctx, sqlDB)
	if err != nil {
		t.Fatal(err)
	}
	if len(history) != 1 || history[0].Reason != "history_started" || history[0].CapturedAt < before {
		t.Fatalf("history = %+v", history)
	}
	if len(history[0].Totals) != 1 || history[0].Totals[0].NetWorth != "100" {
		t.Fatalf("totals = %+v", history[0].Totals)
	}

	var reportedBalance string
	var balanceDate int64
	if err := sqlDB.QueryRow("SELECT reported_balance, balance_date FROM net_worth_snapshot_accounts").Scan(&reportedBalance, &balanceDate); err != nil {
		t.Fatal(err)
	}
	if reportedBalance != "100.00" || balanceDate != 100 {
		t.Fatalf("snapshot account = %s / %d", reportedBalance, balanceDate)
	}
}

func TestSnapshotsPreserveHistoryAcrossManualChangesAndRollback(t *testing.T) {
	sqlDB := openMemDB(t)
	ctx := context.Background()

	manual := ledger.ManualAccountInput{
		Name:        strPtr("Portfolio"),
		Institution: strPtr("Example"),
		Currency:    strPtr("USD"),
		Balance:     strPtr("100.50"),
		AccountType: "investment",
		Included:    boolPtr(true),
	}
	key, err := ledger.CreateManualAccount(ctx, sqlDB, manual, 100)
	if err != nil {
		t.Fatal(err)
	}
	upd1 := manual
	upd1.AccountKey = key
	upd1.Balance = strPtr("150.00")
	if err := ledger.UpdateManualAccount(ctx, sqlDB, upd1, 101); err != nil {
		t.Fatal(err)
	}
	upd2 := upd1
	upd2.Balance = strPtr("160.00")
	upd2.Included = boolPtr(false)
	if err := ledger.UpdateManualAccount(ctx, sqlDB, upd2, 102); err != nil {
		t.Fatal(err)
	}
	if err := ledger.DeleteManualAccount(ctx, sqlDB, key); err != nil {
		t.Fatal(err)
	}

	history, err := ledger.ListNetWorthHistory(ctx, sqlDB)
	if err != nil {
		t.Fatal(err)
	}
	wantReasons := []string{"account_added", "account_updated", "account_updated", "account_removed"}
	if len(history) != len(wantReasons) {
		t.Fatalf("history len = %d, want %d", len(history), len(wantReasons))
	}
	for i, reason := range wantReasons {
		if history[i].Reason != reason {
			t.Fatalf("history[%d].Reason = %q, want %q", i, history[i].Reason, reason)
		}
	}
	if history[0].Totals[0].NetWorth != "100.5" || history[1].Totals[0].NetWorth != "150" || len(history[2].Totals) != 0 || len(history[3].Totals) != 0 {
		t.Fatalf("unexpected totals progression: %+v", history)
	}
}

func TestSyncAndSettingsSnapshotsRollBackOnFailure(t *testing.T) {
	sqlDB := openMemDB(t)
	ctx := context.Background()

	data := &simplefin.AccountSet{
		Accounts: []simplefin.RawAccount{{
			ID:          strPtr("a"),
			Name:        strPtr("Account"),
			Org:         &simplefin.Org{Domain: "bank"},
			Currency:    strPtr("USD"),
			Balance:     strPtr("50"),
			BalanceDate: f64Ptr(100),
		}},
	}
	if err := simplefin.SaveImport(ctx, sqlDB, data, 1, 2, "sync", simplefin.SaveOptions{RecordRange: true}); err != nil {
		t.Fatal(err)
	}
	accounts, _ := ledger.ListAccounts(ctx, sqlDB)
	key := accounts[0].Key

	if err := ledger.SaveAccountSettings(ctx, sqlDB, ledger.AccountSettingsInput{
		AccountKey:  key,
		AccountType: "checking",
		SignMode:    strPtr("as_reported"),
		Included:    boolPtr(true),
	}); err != nil {
		t.Fatal(err)
	}
	data.Accounts[0].Balance = strPtr("75")
	data.Accounts[0].BalanceDate = f64Ptr(101)
	if err := simplefin.SaveImport(ctx, sqlDB, data, 2, 3, "sync", simplefin.SaveOptions{RecordRange: true}); err != nil {
		t.Fatal(err)
	}

	history, _ := ledger.ListNetWorthHistory(ctx, sqlDB)
	if len(history) != 3 || len(history[0].Totals) != 0 || history[1].Totals[0].NetWorth != "50" || history[2].Totals[0].NetWorth != "75" {
		t.Fatalf("unexpected history: %+v", history)
	}

	if err := ledger.SaveAccountSettings(ctx, sqlDB, ledger.AccountSettingsInput{
		AccountKey:  key,
		AccountType: "checking",
		SignMode:    strPtr("invalid"),
		Included:    boolPtr(true),
	}); err == nil {
		t.Fatal("expected error for invalid signMode")
	}
	history, _ = ledger.ListNetWorthHistory(ctx, sqlDB)
	if len(history) != 3 {
		t.Fatalf("expected 3 snapshots after failed settings save, got %d", len(history))
	}

	bad := &simplefin.AccountSet{
		Accounts: []simplefin.RawAccount{{
			ID:          strPtr("a"),
			Name:        strPtr("Account"),
			Org:         &simplefin.Org{Domain: "bank"},
			Currency:    strPtr("USD"),
			Balance:     strPtr("75"),
			BalanceDate: f64Ptr(101),
			Transactions: []simplefin.RawTransaction{{
				ID: strPtr("invalid"),
			}},
		}},
	}
	if err := simplefin.SaveImport(ctx, sqlDB, bad, 3, 4, "sync", simplefin.SaveOptions{RecordRange: true}); err == nil {
		t.Fatal("expected error for invalid transaction")
	}
	history, _ = ledger.ListNetWorthHistory(ctx, sqlDB)
	if len(history) != 3 {
		t.Fatalf("expected 3 snapshots after failed import, got %d", len(history))
	}
}
