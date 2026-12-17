package ledger

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/lancewilhelm/ddby/internal/decimal"
)

// AccountTypes enumerates the valid account classification values.
var AccountTypes = []string{
	"unclassified",
	"checking",
	"savings",
	"cash",
	"investment",
	"credit_card",
	"loan",
	"other_asset",
	"other_liability",
}

var (
	amountPattern   = regexp.MustCompile(`^-?\d{1,15}(?:\.\d{1,8})?$`)
	currencyPattern = regexp.MustCompile(`^[A-Z]{3}$`)
	monthPattern    = regexp.MustCompile(`^\d{4}-\d{2}$`)
)

// ValidationError signals a client input error (HTTP 400).
type ValidationError struct {
	Message string
}

func (e *ValidationError) Error() string { return e.Message }

// NotFoundError signals a missing entity (HTTP 404).
type NotFoundError struct {
	Message string
}

func (e *NotFoundError) Error() string { return e.Message }

// DBTX is implemented by both *sql.DB and *sql.Tx.
type DBTX interface {
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

// Account matches the JSON shape expected by the Vue frontend.
type Account struct {
	Key              string  `json:"key"`
	Name             string  `json:"name"`
	Institution      string  `json:"institution"`
	Currency         string  `json:"currency"`
	Balance          string  `json:"balance"`
	AvailableBalance *string `json:"available_balance"`
	BalanceDate      int64   `json:"balance_date"`
	AccountType      string  `json:"account_type"`
	Included         bool    `json:"included"`
	SignMode         *string `json:"sign_mode"`
	BalanceOverride  *string `json:"balance_override"`
	Source           string  `json:"source"`
	BrokerWarning    string  `json:"broker_warning,omitempty"`
}

// AccountSettingsInput is the payload for PUT /api/account-settings.
type AccountSettingsInput struct {
	AccountKey      string  `json:"accountKey"`
	AccountType     string  `json:"accountType"`
	Included        *bool   `json:"included"`
	SignMode        *string `json:"signMode"`
	BalanceOverride *string `json:"balanceOverride"`
}

// ManualAccountInput is the payload for POST and PUT /api/manual-accounts.
type ManualAccountInput struct {
	AccountKey  string  `json:"accountKey"`
	Name        *string `json:"name"`
	Institution *string `json:"institution"`
	Currency    *string `json:"currency"`
	Balance     *string `json:"balance"`
	AccountType string  `json:"accountType"`
	Included    *bool   `json:"included"`
}

// NetWorthGroup summarizes assets, liabilities, and net worth for one currency.
type NetWorthGroup struct {
	Currency    string `json:"currency"`
	Assets      string `json:"assets"`
	Liabilities string `json:"liabilities"`
	NetWorth    string `json:"netWorth"`
	Count       int    `json:"count"`
}

// NetWorthSummary is the net worth breakdown returned by GET /api/overview.
type NetWorthSummary struct {
	Groups       []NetWorthGroup `json:"groups"`
	Included     int             `json:"included"`
	Unclassified int             `json:"unclassified"`
	Excluded     int             `json:"excluded"`
	Invalid      int             `json:"invalid"`
}

// SnapshotTotal represents one currency row in net_worth_snapshot_totals.
type SnapshotTotal struct {
	SnapshotID   int64  `json:"snapshot_id"`
	Currency     string `json:"currency"`
	NetWorth     string `json:"net_worth"`
	Assets       string `json:"assets"`
	Liabilities  string `json:"liabilities"`
	AccountCount int    `json:"account_count"`
}

// Snapshot represents one row in net_worth_snapshots along with its totals.
type Snapshot struct {
	ID           int64           `json:"id"`
	CapturedAt   int64           `json:"captured_at"`
	Reason       string          `json:"reason"`
	Included     int             `json:"included"`
	Unclassified int             `json:"unclassified"`
	Excluded     int             `json:"excluded"`
	Invalid      int             `json:"invalid"`
	Totals       []SnapshotTotal `json:"totals"`
}

// ImportRecord identifies a requested range. Only partial ranges can be retried.
type ImportRecord struct {
	RetryID     int64  `json:"retryId,omitempty"`
	Start       int64  `json:"start"`
	End         int64  `json:"end"`
	Kind        string `json:"kind"`
	CompletedAt int64  `json:"completed_at"`
}

// TransactionRow represents one joined transaction row returned by GET /api/transactions.
type TransactionRow struct {
	Original     string  `json:"original"`
	Merchant     string  `json:"merchant"`
	Category     string  `json:"category"`
	Source       string  `json:"source"`
	Matched      *string `json:"matched"`
	AccountKey   string  `json:"account_key"`
	ID           string  `json:"id"`
	Posted       int64   `json:"posted"`
	TransactedAt *int64  `json:"transacted_at"`
	Amount       string  `json:"amount"`
	Description  string  `json:"description"`
	Pending      int     `json:"pending"`
	AccountName  string  `json:"account_name"`
	Institution  string  `json:"institution"`
	Currency     string  `json:"currency"`
	Note         string  `json:"note"`
}

// TransactionFilter specifies query parameters for GET /api/transactions.
type TransactionFilter struct {
	Currency  string
	Category  string
	All       bool
	Account   string
	Search    string
	Direction string
	Month     string
	Offset    int
	// Only limits results to these account key and transaction id pairs when
	// it is not nil. An empty, non-nil slice matches nothing.
	Only [][2]string
}

// ListAccounts returns all accounts joined with settings and source.
func ListAccounts(ctx context.Context, q DBTX) ([]Account, error) {
	rows, err := q.QueryContext(ctx, `
		SELECT a.key, a.name, a.institution, a.currency, a.balance, a.available_balance, a.balance_date,
		       COALESCE(s.account_type, 'unclassified') AS account_type,
		       COALESCE(s.included, 1) AS included,
		       s.sign_mode, s.balance_override,
		       CASE WHEN t.account_key IS NOT NULL THEN 'tastytrade' WHEN m.account_key IS NULL THEN 'simplefin' ELSE 'manual' END AS source, COALESCE(t.warning,'')
		FROM accounts a
		LEFT JOIN account_settings s ON s.account_key = a.key
		LEFT JOIN tastytrade_links t ON t.account_key=a.key
 LEFT JOIN manual_accounts m ON m.account_key = a.key
		ORDER BY a.institution, a.name
	`)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()

	accounts := make([]Account, 0)
	for rows.Next() {
		var (
			acc      Account
			avail    sql.NullString
			included int
			signMode sql.NullString
			override sql.NullString
		)
		if err := rows.Scan(
			&acc.Key, &acc.Name, &acc.Institution, &acc.Currency, &acc.Balance, &avail, &acc.BalanceDate,
			&acc.AccountType, &included, &signMode, &override, &acc.Source, &acc.BrokerWarning,
		); err != nil {
			return nil, err
		}
		if avail.Valid {
			v := avail.String
			acc.AvailableBalance = &v
		}
		acc.Included = included != 0
		if signMode.Valid {
			v := signMode.String
			acc.SignMode = &v
		}
		if override.Valid {
			v := override.String
			acc.BalanceOverride = &v
		}
		accounts = append(accounts, acc)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return accounts, nil
}

// IsManualAccount reports whether accountKey exists in manual_accounts.
func IsManualAccount(ctx context.Context, q DBTX, accountKey string) (bool, error) {
	var exists int
	err := q.QueryRowContext(ctx, "SELECT 1 FROM manual_accounts WHERE account_key = ?", accountKey).Scan(&exists)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return true, nil
}

// UpdateAccountSettings validates and upserts account_settings.
func UpdateAccountSettings(ctx context.Context, q DBTX, input AccountSettingsInput) error {
	if input.AccountKey == "" || !slices.Contains(AccountTypes, input.AccountType) || input.Included == nil {
		return &ValidationError{Message: "Choose a valid account and account type."}
	}
	var exists int
	if err := q.QueryRowContext(ctx, "SELECT 1 FROM accounts WHERE key = ?", input.AccountKey).Scan(&exists); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return &NotFoundError{Message: "Account not found."}
		}
		return err
	}

	var signMode any
	var signModeVal string
	if input.SignMode != nil && *input.SignMode != "" {
		signModeVal = *input.SignMode
		if signModeVal != "as_reported" && signModeVal != "inverted" {
			return &ValidationError{Message: "Choose a valid balance direction."}
		}
		signMode = signModeVal
	}
	if *input.Included && input.AccountType != "unclassified" && signMode == nil {
		return &ValidationError{Message: "Choose how the reported balance should be interpreted."}
	}

	var override any
	if input.BalanceOverride != nil {
		if !amountPattern.MatchString(*input.BalanceOverride) {
			return &ValidationError{Message: "Enter a valid manual balance using digits and a decimal point."}
		}
		override = *input.BalanceOverride
	}

	includedInt := 0
	if *input.Included {
		includedInt = 1
	}
	_, err := q.ExecContext(ctx, `
		INSERT INTO account_settings (account_key, account_type, included, sign_mode, balance_override)
		VALUES (?, ?, ?, ?, ?)
		ON CONFLICT(account_key) DO UPDATE SET
			account_type = excluded.account_type,
			included = excluded.included,
			sign_mode = excluded.sign_mode,
			balance_override = excluded.balance_override
	`, input.AccountKey, input.AccountType, includedInt, signMode, override)
	return err
}

// SaveAccountSettings updates settings for a non-manual account and records a net worth snapshot atomically.
func SaveAccountSettings(ctx context.Context, sqlDB *sql.DB, input AccountSettingsInput) error {
	tx, err := sqlDB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	if err := UpdateAccountSettings(ctx, tx, input); err != nil {
		return err
	}
	if _, err := RecordNetWorthSnapshot(ctx, tx, "settings_changed", time.Now().UnixMilli()); err != nil {
		return err
	}
	return tx.Commit()
}

func validateManualAccount(input ManualAccountInput) error {
	if input.Name == nil {
		return &ValidationError{Message: "Enter an account name (up to 120 characters)."}
	}
	trimmedName := strings.TrimSpace(*input.Name)
	if trimmedName == "" || utf8.RuneCountInString(trimmedName) > 120 {
		return &ValidationError{Message: "Enter an account name (up to 120 characters)."}
	}
	if input.Institution == nil || utf8.RuneCountInString(strings.TrimSpace(*input.Institution)) > 120 {
		return &ValidationError{Message: "Enter an institution name of up to 120 characters."}
	}
	if input.Currency == nil || !currencyPattern.MatchString(*input.Currency) {
		return &ValidationError{Message: "Enter a three-letter currency code, such as USD."}
	}
	if input.Balance == nil || !amountPattern.MatchString(*input.Balance) {
		return &ValidationError{Message: "Enter a valid balance using digits and a decimal point."}
	}
	if !slices.Contains(AccountTypes, input.AccountType) || input.Included == nil {
		return &ValidationError{Message: "Choose a valid account type."}
	}
	if *input.Included && input.AccountType == "unclassified" {
		return &ValidationError{Message: "Choose an account type before including it in net worth."}
	}
	return nil
}

// CreateManualAccount inserts a new manual account, its settings, and a net worth snapshot.
func CreateManualAccount(ctx context.Context, sqlDB *sql.DB, input ManualAccountInput, now int64) (string, error) {
	if err := validateManualAccount(input); err != nil {
		return "", err
	}
	if now == 0 {
		now = time.Now().Unix()
	}
	key := "manual:" + uuid.NewString()

	tx, err := sqlDB.BeginTx(ctx, nil)
	if err != nil {
		return "", err
	}
	defer func() { _ = tx.Rollback() }()

	if _, err := tx.ExecContext(ctx,
		"INSERT INTO accounts (key, name, institution, currency, balance, available_balance, balance_date) VALUES (?, ?, ?, ?, ?, NULL, ?)",
		key, strings.TrimSpace(*input.Name), strings.TrimSpace(*input.Institution), *input.Currency, *input.Balance, now,
	); err != nil {
		return "", err
	}
	if _, err := tx.ExecContext(ctx, "INSERT INTO manual_accounts (account_key) VALUES (?)", key); err != nil {
		return "", err
	}

	var signMode *string
	if input.AccountType != "unclassified" {
		v := "as_reported"
		signMode = &v
	}
	if err := UpdateAccountSettings(ctx, tx, AccountSettingsInput{
		AccountKey:      key,
		AccountType:     input.AccountType,
		Included:        input.Included,
		SignMode:        signMode,
		BalanceOverride: nil,
	}); err != nil {
		return "", err
	}
	if _, err := RecordNetWorthSnapshot(ctx, tx, "account_added", time.Now().UnixMilli()); err != nil {
		return "", err
	}
	if err := tx.Commit(); err != nil {
		return "", err
	}
	return key, nil
}

// UpdateManualAccount updates an existing manual account, its settings, and records a snapshot.
func UpdateManualAccount(ctx context.Context, sqlDB *sql.DB, input ManualAccountInput, now int64) error {
	if err := validateManualAccount(input); err != nil {
		return err
	}
	if now == 0 {
		now = time.Now().Unix()
	}
	isManual, err := IsManualAccount(ctx, sqlDB, input.AccountKey)
	if err != nil {
		return err
	}
	if !isManual {
		return &NotFoundError{Message: "Manual account not found."}
	}

	tx, err := sqlDB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	if _, err := tx.ExecContext(ctx,
		"UPDATE accounts SET name = ?, institution = ?, currency = ?, balance = ?, balance_date = ? WHERE key = ?",
		strings.TrimSpace(*input.Name), strings.TrimSpace(*input.Institution), *input.Currency, *input.Balance, now, input.AccountKey,
	); err != nil {
		return err
	}

	var signMode *string
	if input.AccountType != "unclassified" {
		v := "as_reported"
		signMode = &v
	}
	if err := UpdateAccountSettings(ctx, tx, AccountSettingsInput{
		AccountKey:      input.AccountKey,
		AccountType:     input.AccountType,
		Included:        input.Included,
		SignMode:        signMode,
		BalanceOverride: nil,
	}); err != nil {
		return err
	}
	if _, err := RecordNetWorthSnapshot(ctx, tx, "account_updated", time.Now().UnixMilli()); err != nil {
		return err
	}
	return tx.Commit()
}

// DeleteManualAccount deletes a manual account that has no linked transactions and records a snapshot.
func DeleteManualAccount(ctx context.Context, sqlDB *sql.DB, key string) error {
	isManual, err := IsManualAccount(ctx, sqlDB, key)
	if err != nil {
		return err
	}
	if !isManual {
		return &NotFoundError{Message: "Manual account not found."}
	}

	var hasTx int
	err = sqlDB.QueryRowContext(ctx, "SELECT 1 FROM transactions WHERE account_key = ? LIMIT 1", key).Scan(&hasTx)
	if err == nil {
		return &ValidationError{Message: "This account has transactions and cannot be deleted here."}
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return err
	}

	tx, err := sqlDB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	if _, err := tx.ExecContext(ctx, "DELETE FROM account_settings WHERE account_key = ?", key); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, "DELETE FROM manual_accounts WHERE account_key = ?", key); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, "DELETE FROM accounts WHERE key = ?", key); err != nil {
		return err
	}
	if _, err := RecordNetWorthSnapshot(ctx, tx, "account_removed", time.Now().UnixMilli()); err != nil {
		return err
	}
	return tx.Commit()
}

// CalculateNetWorth computes per-currency assets, liabilities, and net worth
// using exact base-10 decimal arithmetic.
func CalculateNetWorth(accounts []Account) NetWorthSummary {
	type accumulator struct {
		currency    string
		assets      decimal.Decimal
		liabilities decimal.Decimal
		count       int
	}
	order := make([]string, 0)
	byCurrency := make(map[string]*accumulator)

	summary := NetWorthSummary{Groups: make([]NetWorthGroup, 0)}
	for _, acc := range accounts {
		if !acc.Included {
			summary.Excluded++
			continue
		}
		if acc.AccountType == "unclassified" || !slices.Contains(AccountTypes, acc.AccountType) || acc.SignMode == nil || *acc.SignMode == "" {
			summary.Unclassified++
			continue
		}
		rawAmount := acc.Balance
		if acc.BalanceOverride != nil {
			rawAmount = *acc.BalanceOverride
		}
		val, err := decimal.Parse(rawAmount)
		if err != nil {
			summary.Invalid++
			continue
		}
		// Manual overrides are entered as signed contributions, independent of provider sign mode.
		if acc.BalanceOverride == nil && *acc.SignMode == "inverted" {
			val = val.Neg()
		}

		group, ok := byCurrency[acc.Currency]
		if !ok {
			group = &accumulator{
				currency:    acc.Currency,
				assets:      decimal.Zero(),
				liabilities: decimal.Zero(),
			}
			byCurrency[acc.Currency] = group
			order = append(order, acc.Currency)
		}
		if val.IsNegative() && !val.IsZero() {
			group.liabilities = group.liabilities.Add(val)
		} else {
			group.assets = group.assets.Add(val)
		}
		group.count++
		summary.Included++
	}

	for _, currency := range order {
		g := byCurrency[currency]
		summary.Groups = append(summary.Groups, NetWorthGroup{
			Currency:    g.currency,
			Assets:      g.assets.String(),
			Liabilities: g.liabilities.String(),
			NetWorth:    g.assets.Add(g.liabilities).String(),
			Count:       g.count,
		})
	}
	return summary
}

// RecordNetWorthSnapshot saves a snapshot of current accounts and calculated totals.
// Callers should run this inside the same transaction as the mutating change.
func RecordNetWorthSnapshot(ctx context.Context, q DBTX, reason string, capturedAt int64) (int64, error) {
	if capturedAt == 0 {
		capturedAt = time.Now().UnixMilli()
	}
	accounts, err := ListAccounts(ctx, q)
	if err != nil {
		return 0, err
	}
	totals := CalculateNetWorth(accounts)

	res, err := q.ExecContext(ctx,
		"INSERT INTO net_worth_snapshots (captured_at, reason, included, unclassified, excluded, invalid) VALUES (?, ?, ?, ?, ?, ?)",
		capturedAt, reason, totals.Included, totals.Unclassified, totals.Excluded, totals.Invalid,
	)
	if err != nil {
		return 0, err
	}
	snapshotID, err := res.LastInsertId()
	if err != nil {
		return 0, err
	}

	for _, g := range totals.Groups {
		if _, err := q.ExecContext(ctx,
			"INSERT INTO net_worth_snapshot_totals (snapshot_id, currency, net_worth, assets, liabilities, account_count) VALUES (?, ?, ?, ?, ?, ?)",
			snapshotID, g.Currency, g.NetWorth, g.Assets, g.Liabilities, g.Count,
		); err != nil {
			return 0, err
		}
	}
	for _, acc := range accounts {
		includedInt := 0
		if acc.Included {
			includedInt = 1
		}
		var override any
		if acc.BalanceOverride != nil {
			override = *acc.BalanceOverride
		}
		var signMode any
		if acc.SignMode != nil {
			signMode = *acc.SignMode
		}
		if _, err := q.ExecContext(ctx,
			`INSERT INTO net_worth_snapshot_accounts
				(snapshot_id, account_key, name, source, currency, reported_balance, balance_date, balance_override, account_type, included, sign_mode)
			 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			snapshotID, acc.Key, acc.Name, acc.Source, acc.Currency, acc.Balance, acc.BalanceDate, override, acc.AccountType, includedInt, signMode,
		); err != nil {
			return 0, err
		}
	}
	return snapshotID, nil
}

// InitializeNetWorthHistory records an initial snapshot once if accounts already exist
// without any recorded snapshots.
func InitializeNetWorthHistory(ctx context.Context, sqlDB *sql.DB) error {
	var hasSnapshot int
	err := sqlDB.QueryRowContext(ctx, "SELECT 1 FROM net_worth_snapshots LIMIT 1").Scan(&hasSnapshot)
	if err == nil {
		return nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	var hasAccount int
	err = sqlDB.QueryRowContext(ctx, "SELECT 1 FROM accounts LIMIT 1").Scan(&hasAccount)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}

	tx, err := sqlDB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	if _, err := RecordNetWorthSnapshot(ctx, tx, "history_started", time.Now().UnixMilli()); err != nil {
		return err
	}
	return tx.Commit()
}

// ListNetWorthHistory returns all recorded net worth snapshots in chronological order.
func ListNetWorthHistory(ctx context.Context, q DBTX) ([]Snapshot, error) {
	rows, err := q.QueryContext(ctx,
		"SELECT id, captured_at, reason, included, unclassified, excluded, invalid FROM net_worth_snapshots ORDER BY captured_at, id",
	)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()

	snapshots := make([]Snapshot, 0)
	indexByID := make(map[int64]int)
	for rows.Next() {
		var s Snapshot
		if err := rows.Scan(&s.ID, &s.CapturedAt, &s.Reason, &s.Included, &s.Unclassified, &s.Excluded, &s.Invalid); err != nil {
			return nil, err
		}
		s.Totals = make([]SnapshotTotal, 0)
		indexByID[s.ID] = len(snapshots)
		snapshots = append(snapshots, s)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}

	tRows, err := q.QueryContext(ctx,
		"SELECT snapshot_id, currency, net_worth, assets, liabilities, account_count FROM net_worth_snapshot_totals ORDER BY snapshot_id, currency",
	)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tRows.Close() }()

	for tRows.Next() {
		var t SnapshotTotal
		if err := tRows.Scan(&t.SnapshotID, &t.Currency, &t.NetWorth, &t.Assets, &t.Liabilities, &t.AccountCount); err != nil {
			return nil, err
		}
		if idx, ok := indexByID[t.SnapshotID]; ok {
			snapshots[idx].Totals = append(snapshots[idx].Totals, t)
		}
	}
	if err := tRows.Err(); err != nil {
		return nil, err
	}
	return snapshots, nil
}

// ListImports returns recorded import ranges newest-first by start timestamp.
func ListImports(ctx context.Context, q DBTX) ([]ImportRecord, error) {
	rows, err := q.QueryContext(ctx, `SELECT start,end,kind,completed_at,0 FROM imports
 UNION ALL SELECT start,end,kind,completed_at,id FROM partial_imports ORDER BY start DESC,completed_at DESC`)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()

	records := make([]ImportRecord, 0)
	for rows.Next() {
		var r ImportRecord
		if err := rows.Scan(&r.Start, &r.End, &r.Kind, &r.CompletedAt, &r.RetryID); err != nil {
			return nil, err
		}
		records = append(records, r)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return records, nil
}

// CountTransactions returns the total number of stored transactions.
func CountTransactions(ctx context.Context, q DBTX) (int, error) {
	var count int
	if err := q.QueryRowContext(ctx, "SELECT COUNT(*) FROM transactions").Scan(&count); err != nil {
		return 0, err
	}
	return count, nil
}

// ListTransactions returns a filtered, paginated page of transactions along with total match count.
func ListTransactions(ctx context.Context, q DBTX, filter TransactionFilter) ([]TransactionRow, int, int, error) {
	where := make([]string, 0, 4)
	params := make([]any, 0, 5)

	if filter.Currency != "" {
		where = append(where, "t.account_key IN (SELECT key FROM accounts WHERE currency=?)")
		params = append(params, filter.Currency)
	}
	if filter.Category != "" {
		// Spending rows must match the exact category grouped by Insights.
		if filter.Direction == "spending" {
			where = append(where, "t.category = ? COLLATE BINARY")
		} else {
			where = append(where, "t.category = ? COLLATE NOCASE")
		}
		params = append(params, filter.Category)
	}
	if filter.Account != "" {
		where = append(where, "t.account_key = ?")
		params = append(params, filter.Account)
	}
	if filter.Search != "" {
		escaped := strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(strings.ToLower(filter.Search))
		where = append(where, `(LOWER(t.description) LIKE ? ESCAPE '\' OR LOWER(coalesce(n.note,'')) LIKE ? ESCAPE '\')`)
		params = append(params, "%"+escaped+"%", "%"+escaped+"%")
	}
	switch filter.Direction {
	case "in":
		where = append(where, "CAST(t.amount AS REAL) > 0")
	case "spending":
		where = append(where, "t.pending=0 AND lower(t.category) NOT IN ('transfer','transfers') AND CAST(t.amount AS REAL) < 0")
	case "out":
		where = append(where, "CAST(t.amount AS REAL) < 0")
	}
	if filter.Only != nil {
		if len(filter.Only) == 0 {
			where = append(where, "0")
		} else {
			where = append(where, "(t.account_key,t.id) IN (VALUES "+strings.TrimSuffix(strings.Repeat("(?,?),", len(filter.Only)), ",")+")")
			for _, pair := range filter.Only {
				params = append(params, pair[0], pair[1])
			}
		}
	}
	if monthPattern.MatchString(filter.Month) {
		if startTime, err := time.Parse("2006-01", filter.Month); err == nil {
			startTime = startTime.UTC()
			endTime := startTime.AddDate(0, 1, 0)
			where = append(where, "t.posted >= ? AND t.posted < ?")
			params = append(params, startTime.Unix(), endTime.Unix())
		}
	}

	clause := ""
	if len(where) > 0 {
		clause = "WHERE " + strings.Join(where, " AND ")
	}

	var count int
	if err := q.QueryRowContext(ctx, fmt.Sprintf("SELECT COUNT(*) FROM entries t LEFT JOIN transaction_notes n USING(account_key,id) %s", clause), params...).Scan(&count); err != nil {
		return nil, 0, 0, err
	}

	offset := filter.Offset
	if offset < 0 {
		offset = 0
	} else if offset > 1_000_000 {
		offset = 1_000_000
	}

	limit := 50
	if filter.All {
		limit = -1
		offset = 0
	}
	queryParams := append(params, limit, offset)
	rows, err := q.QueryContext(ctx, fmt.Sprintf(`
		SELECT t.account_key, t.id, t.posted, t.transacted_at, t.amount, t.description, t.pending,
		       a.name AS account_name, a.institution, a.currency,t.category,t.source,t.matched,t.original,
		       coalesce(n.note,'')
		FROM entries t
		JOIN accounts a ON a.key = t.account_key
		LEFT JOIN transaction_notes n ON n.account_key = t.account_key AND n.id = t.id
		%s
		ORDER BY t.pending DESC, t.posted DESC, t.id DESC,t.account_key,t.category
		LIMIT ? OFFSET ?
	`, clause), queryParams...)
	if err != nil {
		return nil, 0, 0, err
	}
	defer func() { _ = rows.Close() }()

	result := make([]TransactionRow, 0)
	for rows.Next() {
		var (
			row          TransactionRow
			transactedAt sql.NullInt64
		)
		if err := rows.Scan(
			&row.AccountKey, &row.ID, &row.Posted, &transactedAt, &row.Amount, &row.Description, &row.Pending,
			&row.AccountName, &row.Institution, &row.Currency, &row.Category, &row.Source, &row.Matched, &row.Original, &row.Note,
		); err != nil {
			return nil, 0, 0, err
		}
		row.Merchant = Merchant(row.Description)
		if transactedAt.Valid {
			v := transactedAt.Int64
			row.TransactedAt = &v
		}
		result = append(result, row)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, 0, err
	}
	return result, count, offset, nil
}
