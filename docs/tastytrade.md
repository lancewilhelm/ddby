# Connect tastytrade to DDBY

Keep SimpleFIN connected for your other institutions. DDBY can also read Net Liq and cash available to withdraw from a personal tastytrade login. This connection handles USD investment balances only.

## Set up access

1. Enable two-factor authentication. In tastytrade, open **Manage → My Profile → API → OAuth Applications** and register a personal application. Select only **read**. For **Callback URL** (Redirect URI), enter `https://localhost`. The form requires a full URL. DDBY uses a [personal grant](https://developer.tastytrade.com/docs/authentication/oauth2/), so you can use this placeholder even on Unraid. No public address or open port is needed. Save the client secret when it appears. tastytrade shows it only once.
2. Select **Manage → Create Grant** and save the refresh token. Keep both values private. Anyone who can access your DDBY server can see account balances and change links. Restrict access to trusted users.
3. In DDBY, open **Settings → Set up tastytrade** over HTTPS, localhost or a trusted private connection. Paste the client secret and refresh token, then select **Connect tastytrade**. DDBY verifies access before saving either value. No restart is required.
4. Open **Accounts** to discover connected investments. New accounts appear with a **Needs review** badge. Compare the last four digits, type, Net Liq and withdrawal amount with tastytrade. Select **Sync tastytrade** to check again without using a SimpleFIN request.

DDBY saves the credentials in an owner-only file called `tastytrade-access` beside the configured SimpleFIN access file. The default is `.local/tastytrade-access` locally or `/app/data/tastytrade-access` in Docker. Protect this file and its backups. The dashboard cannot display or replace stored credentials.

Existing installations can still supply both `TASTYTRADE_CLIENT_SECRET` and `TASTYTRADE_REFRESH_TOKEN`. These take precedence over the file. To switch to browser setup, remove both variables and restart DDBY.

## Review accounts

Select **Edit** and choose an account type such as **Investment**. Leave **Include in tracked net worth** on and select **Save account** to count Net Liq. Turn inclusion off to exclude the account. New balances stay out of net worth until classified.

If you already track the same account manually, use **Match manual accounts** before saving its settings. Choose the corresponding manual USD investment and select **Link account**. DDBY keeps your name, account key, inclusion setting and prior snapshots. A broker account can have only one link. Keep duplicate SimpleFIN cash and buying power entries excluded.

**Overview → Sync accounts** and scheduled syncs refresh both providers. Each successful provider saves its own snapshot. The household chart shows the last snapshot of each day. SimpleFIN’s request limit applies only to SimpleFIN calls. Importing older SimpleFIN transactions leaves tastytrade alone.

## Read the balances

The [account balances endpoint](https://developer.tastytrade.com/reference/balances-and-positions/getAccountsAccountNumberBalances/) returns all three values in one request per account.

- DDBY uses `net-liquidating-value` as the investment balance by default. It estimates what would remain after closing all positions. Execution prices can differ.
- DDBY shows `cash-available-to-withdraw` separately when available. It does not increase net worth.
- Account cards show the broker’s `updated-at` timestamp. **Sync activity** shows when DDBY received the balance.



## Explore Net Liq history

In **Accounts → Net Liq history**, choose a linked investment and move the slider or use the arrow keys to inspect each close. DDBY requests [one year of Net Liq history](https://developer.tastytrade.com/reference/net-liquidating-value-history/getNetLiqHistory/) and retains saved points across syncs. Deposits and withdrawals affect the series. This chart does not estimate historical household net worth or investment returns.

If a request fails, check the warning on the account and the timestamp. DDBY keeps the last good balance and history. A history outage alone does not block a current balance update. If access was revoked, create a new grant. For browser setup, remove the old tastytrade access file on the server and reload Settings to reconnect. If using environment variables, update them and restart DDBY.

**Switch to manual** stops updates for that account, keeps the last reported Net Liq and clears any override or sign reversal. Saved broker history remains in SQLite and reappears if you link the same broker account again. To revoke access entirely, delete the grant in tastytrade and remove the saved access file or both variables from DDBY.

## Plaid Investments

**Plaid lists tastytrade as supported for Investments.** Plaid’s [US coverage file](https://plaid.com/documents/us_institution_coverage.csv) lists tastytrade (`ins_138270`) with `investments=1`. The [coverage explorer](https://plaid.com/docs/institutions/) is a snapshot. Check the Dashboard for current availability.

Plaid defines [`balances.current`](https://plaid.com/docs/api/products/investments/) as the asset value that the institution reports. Plaid does not guarantee that it equals tastytrade’s net liquidation value. [Updates often arrive overnight](https://plaid.com/docs/investments/). Compare values from the same market close, ideally with open options and a margin debit, before replacing the manual balance.

**Cost for one connection.** Plaid’s [free Trial](https://plaid.com/docs/account/billing/) includes Investments and Refresh for eligible US and Canadian teams created on or after April 15, 2026. It allows 10 production connections (Items) in total. Removing one does not restore a slot.

On a [paid plan](https://plaid.com/docs/account/billing/), request only `/investments/holdings/get` for the balance. Plaid charges monthly per Item for Holdings, adds a second subscription if you request investment transactions, and bills on-demand refreshes per request. Existing subscriptions become billable when you upgrade. Check the rate in your Plaid agreement.
