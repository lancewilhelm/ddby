# DDBY

A local-first personal finance dashboard. DDBY (dollar-dollar bills, y’all) reads accounts and transactions (posted and pending) through SimpleFIN, saves them in SQLite, and lets you browse the data in Vue. No account credentials are entered into the site.

## Requirements

- Node.js 22.13 or newer (Node's built-in SQLite module is used)
- A [SimpleFIN Bridge](https://bridge.simplefin.org/) account and setup token

## Get started

```sh
npm install
```

Create a setup token in SimpleFIN Bridge, then run this command in a terminal:

```sh
npm run setup:simplefin
```

Paste the setup token at the prompt and press Enter. The token stays hidden while you paste. This command works in zsh, bash, and other shells.

DDBY claims the setup token once and stores the resulting access URL in `.local/simplefin-access` with owner-only permissions. Keep this file private and back it up securely. A setup token cannot be claimed twice.

For non-interactive setup, provide `SIMPLEFIN_SETUP_TOKEN` as an environment variable. You can also provide an existing access URL through `SIMPLEFIN_ACCESS_URL`, or set `SIMPLEFIN_ACCESS_FILE` to the path of a protected file containing the URL. Environment variables can also be placed in the ignored `.env` file. Do not commit credentials.

```sh
npm run dev
```

Open http://127.0.0.1:3001. The development server serves both the Vue app and the API on this one address. Vue changes reload automatically. Restart the server after changing server code. For a production-style process, run `npm run build` followed by `npm start` and open the same address. The server listens only on loopback; this app has no user authentication and is intended for a trusted local computer, not public hosting.

## Using it

1. Click **Sync accounts** to request approximately the most recent month of transactions and current account balances.
2. Click **Import previous month** to request one additional month before the oldest requested date, with a five-day overlap. Repeat as desired. The history card shows the oldest successfully requested date and the individual requested ranges. Banks differ in how far back they provide data, so a successfully requested range is not a guarantee that the institution supplied every transaction.
3. Later syncs overlap the latest request by five days and catch up to the present. Larger gaps are split into requests shorter than SimpleFIN Bridge's 90-day limit. Each sync looks back at least 14 days so long-running holds are seen. Transactions are upserted by account and transaction ID, so overlap does not create duplicates.
   Syncs also request pending transactions. They are stored with a pending flag and shown at the top of **Transactions**. Each sync replaces an account's pending transactions with SimpleFIN's current list: one that posts under the same ID becomes a posted transaction, and one that posts under a new ID (or is dropped by the bank) is removed in favor of the posted version. Pending transactions do not affect balances or net worth, which come from the balances SimpleFIN reports. Banks that do not support pending transactions simply return none.
4. Open **Transactions** to search descriptions or filter by account, money in/out, and UTC month. The table is paginated. Balances are shown per currency; totals are not converted between currencies.

## Manage accounts and net worth

Open **Accounts** to classify each connected account or add an account manually. New accounts need review and are excluded from tracked net worth until you classify them. You can exclude any account, for example a duplicate. For a credit card or loan, choose whether SimpleFIN reports money owed as a positive or negative amount. DDBY converts that convention into a signed contribution, so a credit or overpayment can increase net worth.

The overview shows tracked net worth, positive contributions as assets and credits, and negative contributions as liabilities. The totals include only classified, included accounts and keep currencies separate. They do not include assets or debts you have not added.

To correct a balance, choose **Manual balance** for the account. Enter a positive amount for an asset or credit and a negative amount for money owed. The manual value remains fixed across syncs until you change it or select **SimpleFIN balance** again. DDBY keeps and shows the original SimpleFIN balance separately. Account settings also remain in place when transactions and balances sync.

To track a balance SimpleFIN does not provide, select **Add manual account** on the Accounts page. Enter a signed current balance and update it as needed. A manual account has no imported transactions and stays separate from connected accounts. Exclude duplicate connected accounts from tracked net worth to avoid counting the same assets twice. You can edit or delete manual accounts from the Accounts page.

## Net worth history

The overview shows tracked net worth over time. DDBY records a snapshot when you sync, import history, or change an account or its settings. Each snapshot preserves the balances and account settings used for that calculation. The chart shows the last snapshot of each day in your local time and keeps currencies separate.

History begins when DDBY first records a snapshot. Earlier account balances were overwritten, so DDBY cannot reconstruct a past net worth from the existing data. A point reflects the latest balance DDBY knew when it was recorded, which may be older than the recording date. Account inclusion and classification changes affect future snapshots rather than rewriting previous ones, so they can create changes in the line. Removing a manual account does not remove its past snapshots.

SimpleFIN Bridge expects 24 or fewer account requests per day; each sync or month of history can consume one or more requests. A request can take several minutes, including time spent following SimpleFIN redirects. If some connections fail, accounts that synced are still saved and the failing connections are listed; the range is not recorded, so the next sync requests it again. If nothing could be synced, the error is shown. A long sync may save earlier successful chunks even if a later one fails. Posted transactions that disappear or receive a new ID upstream are not automatically deleted or matched.

The default database is `data/ledger.sqlite` (plus SQLite's temporary WAL files). Set `DATABASE_PATH` to change it; keep the database and its directory private, and use a SQLite-aware backup when the app is running. The access file and database are ignored by Git. Existing databases from other applications are not migrated.

Run `npm test` to exercise the import and storage behavior. SimpleFIN's [protocol](https://www.simplefin.org/protocol.html) and [developer guide](https://beta-bridge.simplefin.org/info/developers) describe the upstream response and limits.
