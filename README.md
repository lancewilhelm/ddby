# DDBY

A local-first personal finance dashboard. DDBY (dollar-dollar bills, y’all) reads accounts and transactions (posted and pending) through SimpleFIN, saves them in SQLite, and serves a Vue SPA from a single static Go binary. No bank credentials are entered into the site.

## Docker and Unraid deployment

DDBY publishes a minimal multi-architecture `FROM scratch` Docker image (`linux/amd64` and `linux/arm64`) to GitHub Container Registry at `ghcr.io/lancewilhelm/ddby`. The image contains the static Go binary (`/app/ddby`) with the embedded Vue 3 web app and CA certificates. All persistent data (the SQLite database and connection files) lives under `/app/data`.

> **Access control:** DDBY has no built-in login and trusts clients on your LAN. Do not expose it directly to the public internet without placing it behind an authenticated reverse proxy or VPN such as Tailscale.

### Image tags

| Tag | Contents |
| --- | --- |
| `edge` | Latest build from the `main` branch |
| `stable` | Latest non-prerelease GitHub release (once tagged) |
| `vX.Y.Z` | Pinned release version, such as `v1.0.0` |

### Run with Docker

```sh
docker run -d \
  --name ddby \
  --restart unless-stopped \
  -p 3001:3001 \
  -v /path/to/appdata/ddby:/app/data \
  ghcr.io/lancewilhelm/ddby:edge
```

Or with Docker Compose (`compose.yaml`):

```yaml
services:
  ddby:
    image: ghcr.io/lancewilhelm/ddby:edge
    container_name: ddby
    restart: unless-stopped
    ports:
      - '3001:3001'
    volumes:
      - ./data:/app/data
```

Start the stack with `docker compose up -d`, and then open `http://<host-ip>:3001`.

### Run on Unraid

In the Unraid WebGUI, go to **Docker** → **Add Container** (switch **Advanced View** on if you want to set WebUI and Extra Parameters):

- **Name:** `ddby`
- **Repository:** `ghcr.io/lancewilhelm/ddby:edge` (or `:stable` once you publish a release)
- **Network Type:** `Bridge` (or your custom Docker network)
- **WebUI:** `http://[IP]:[PORT:3001]`
- **Extra Parameters:** `--user 99:100` (Unraid appdata shares are owned by `nobody:users`, UID `99` / GID `100`; omit this only if you instead make the host directory writable by `1001:1001`)
- **Port:** Add a TCP port mapping with **Container Port** `3001` and **Host Port** `3001` (or any free host port)
- **Path:** Add a Read/Write path mapping with **Container Path** `/app/data` and **Host Path** `/mnt/user/appdata/ddby` (keep `appdata` on a cache or SSD pool so SQLite WAL locking stays fast and on a single disk)

### Connect SimpleFIN (or migrate existing data)

**Fresh setup** — Open **Settings → Set up SimpleFIN** on a trusted connection such as HTTPS, localhost or your private Tailscale network. Select [Get a setup token from SimpleFIN Bridge](https://bridge.simplefin.org/simplefin/create), paste the one-time token into DDBY and select **Connect SimpleFIN**. Then select **Overview → Sync accounts**. If scheduled sync is enabled, it can also run automatically. If a bank later needs you to sign in again, follow the SimpleFIN Bridge link in **Settings** to reconnect it.

DDBY saves the access URL on the server with owner-only permissions. The form only appears before setup and cannot replace existing credentials. Anyone who can reach an unconfigured dashboard can initiate setup, so restrict access before starting DDBY. If migrating an existing ledger, follow the migration steps below instead.

**Terminal setup** — You can also claim a setup token inside the running container.

```sh
docker exec -it ddby /app/ddby claim
```

Paste the setup token at the prompt and press Enter. The token stays hidden while you paste, and DDBY writes the access URL to `/app/data/simplefin-access` with owner-only permissions. For non-interactive setup, pass `SIMPLEFIN_SETUP_TOKEN` to `ddby claim`, or set `SIMPLEFIN_ACCESS_URL` as an environment variable on the container.

**Migrating an existing local install:** Stop the container, copy your existing `data/ledger.sqlite` (plus `ledger.sqlite-wal` and `ledger.sqlite-shm` if present) and `.local/simplefin-access` into `/mnt/user/appdata/ddby/` (as `ledger.sqlite` and `simplefin-access`), check that the files are owned by the container user (`99:100` with `--user 99:100`, or `1001:1001` with the default user), and start the container again.

### Connect tastytrade (optional)

Use a personal read-only grant to sync Net Liq and cash available to withdraw. When registering the OAuth application, enter `https://localhost` for **Callback URL** (Redirect URI). Open **Settings → Set up tastytrade** and enter the client secret and refresh token. DDBY verifies and stores them on the server. Open **Accounts** to discover investments under **Needs review**. Choose **Edit** to classify them or match an existing manual investment. See [tastytrade setup](docs/tastytrade.md) for setup, matching and troubleshooting.

### Permissions

The container runs as the non-root user `ddby` (UID `1001`, GID `1001`) by default and includes a sticky writable `/tmp` directory (`1777`) so SQLite temporary files work under both the default user and custom `--user` mappings. Ensure that the host directory mounted at `/app/data` is writable by whichever UID/GID the container uses.

### Environment variables

| Variable | Container default | Local default | Purpose |
| --- | --- | --- | --- |
| `HOST` | `0.0.0.0` | `127.0.0.1` | Listen address |
| `PORT` | `3001` | `3001` | Listen port |
| `DATABASE_PATH` | `/app/data/ledger.sqlite` | `data/ledger.sqlite` | SQLite database file path |
| `SIMPLEFIN_ACCESS_FILE` | `/app/data/simplefin-access` | `.local/simplefin-access` | File containing the SimpleFIN access URL |
| `SIMPLEFIN_ACCESS_URL` | *(unset)* | *(unset)* | Direct SimpleFIN access URL (overrides `SIMPLEFIN_ACCESS_FILE`) |
| `TRUSTED_ORIGINS` | *(unset)* | *(unset)* | Optional comma-separated list of extra allowed browser origins |

## Categories and reports

In **Transactions**, select the category under a description to edit a posted transaction. Check **Apply a merchant rule** to match a phrase across accounts. You can also add, rename or remove rules under **Merchant rules**. Rules start empty. Rules run locally. Optional model suggestions are described below.

1. A manual category applies to one account and transaction ID. Choose **Use automatic category** to remove it. Pending charges can disappear or change IDs, so you can only set merchant rules for them.
2. Rules match literal text anywhere in a description, ignoring ASCII case. The longest phrase wins. Equal lengths use alphabetical order under SQLite NOCASE. For example, “Market Cafe” can match Dining while “Market” matches Groceries. A rule change applies immediately to historical and future rows.
3. DDBY identifies paired transfers and preserves splits. For other posted transactions, you can enable **Settings → Categorize new transactions on sync**. The setting starts off and applies to everyone using the ledger.
4. When enabled, sync and history imports apply high-confidence local matches to newly posted rows. They leave previously imported transactions alone. These matches appear as **Automatic**. Turning the setting off stops future matches and keeps previously assigned categories. No model calls run during sync.

The 18 standard categories are Financial, Entertainment, Dining & Drinks, Groceries, Shopping, Gifts & Donations, Pets, Transportation, Family & Kids, Services, Education, Housing, Income, Transfers, Health & Wellness, Other, Bills & Utilities and Travel. You can still enter custom names.

Use **Export CSV** to download all transactions that match the current filters across all pages. The history export on **Insights** includes every recorded snapshot and its totals by currency. Spreadsheet-sensitive text may have a leading apostrophe.

**Insights** groups posted activity by UTC month and currency across all imported accounts, including those excluded from net worth. Income includes all inflows, including refunds. Spending includes all outflows. Savings is the difference. Mark both sides of transfers and card payments as **Transfers** (or the earlier **Transfer**) to omit them from cash flow and the planning calendar. Expand a month to inspect spending by category. Missing months are omitted. Partial imports can skew these figures.

**Subscriptions** lists charges that keep coming back and what they cost per month and per year. Each item is one series of charges at a merchant on one account. Two plans with different prices at the same merchant are separate items. DDBY suggests a possible subscription in three cases:

- The merchant is a known service, such as Netflix or Spotify, or its description mentions a subscription or membership. One charge is enough.
- Two charges have the same price and are one month, quarter or year apart, with no other charges at that merchant.
- Three charges come at a regular interval, with at least two adjacent equal amounts.

The last two rules skip Dining & Drinks, Groceries and transfers, so categorizing transactions removes false matches. With a single charge, the cadence is a guess. Select **Confirm** to count an item in your total, then correct how often it renews if needed. Select **Not a subscription** to dismiss it, or **Add** to pick a charge that DDBY missed. Decisions stay with the series as new charges arrive, including after a price change. A replacement card with a new account starts a new series.

An item shows **Stopped?** and leaves the total when its next charge is overdue by more than 4 days for weekly and two-week cadences, 10 days for monthly and quarterly, or 15 days for yearly. DDBY measures this against the last time that account received data. Refunds and statement credits do not reduce the amounts.

The planning calendar and the `insights` MCP tool use their own, stricter rule. They do not read your decisions on **Subscriptions**. A recurring expense there requires three consecutive debits with the same account, currency and normalized merchant. At least two adjacent amounts must match. Both gaps must fit the same range in days, either 6–8, 13–15, 26–35, 80–100 or 350–380. This can miss variable bills.

Compare any two snapshots to see which accounts changed net worth. The comparison uses each snapshot's settings and treats a missing or excluded account as a zero contribution.

## Review and planning

### Transactions and transfers

DDBY keeps the original bank description. For grouping, it standardizes case and spaces, strips common trailing reference numbers and combines common Amazon marketplace names while keeping Prime separate. Check the original description when a merchant looks wrong.

At startup and during each import, DDBY looks for opposite posted amounts in the same currency on different accounts within 72 hours. At least one description must indicate a transfer or payment. Both sides must have exactly one candidate. A **Paired** label shows the other account. Assign a non-transfer category to either side to unpair it. Manual categories and rules take priority. Explicit Transfer labels still apply independently.

Select a posted transaction's category and choose **Split transaction**. Enter positive amounts for 2–12 distinct categories. They must total the original amount exactly. Each part inherits the original sign and appears separately in filters, reports, CSV and MCP. The transaction count on the overview counts the original once. Select any part to replace or undo the entire split. A changed amount from the provider clears its obsolete split. Splits take priority over matching and are omitted from pattern detection.

### Review

- **Inbox** includes past and new uncategorized transactions. DDBY compares approved categories for the same normalized merchant, currency and payment direction. One or two consistent choices give medium confidence. Three or more give high confidence. Conflicting choices leave the suggestion blank. Automatic assignments never count as approvals. **Transfer** and **Transfers** count together. Other and non-transfer categories on transfer-like descriptions stay at medium confidence.
- **Rules** shows your most frequently approved merchants first. Search by merchant or category and filter by status. **Edit** sets a high-confidence category for that exact merchant, direction and currency. **Disable** stops local matches. **Restore history** removes the edit or block and uses your current approvals again. These changes leave saved transactions alone. Expand **Merchant rules** to manage broader phrase rules, which also affect past transactions.
- **AI suggest** skips high-confidence local matches in the Inbox. It groups remaining results by merchant and sends up to 12 distinct names per request from the server to your selected provider. The confirmation shows the request count. API charges or plan limits may apply. The model estimates high, medium or low confidence. These labels are not measured probabilities. Suggestions continue running in the background if you leave the page or close the tab, and unsaved estimates persist in SQLite until you approve, edit or clear them.
- **Approve high confidence** saves up to 5,000 matching Inbox suggestions, including rows below **Show more**. Filter by month, merchant, account or category first to narrow the selection. Edited rows and rule drafts require individual confirmation.
- **Audit** lists posted manual, rule and automatic categories. Filter to automatic assignments or use AI to compare past choices and select **Proposed changes**. Confirm corrections individually. Confirming a rule match sets an override for that transaction only. Review splits and paired transfers in **Transactions**.
- **Alerts** highlights possible duplicates within 24 hours, changes from two equal recurring prices and charges of at least twice the median of the previous 3–9 payments at a merchant on the same account. These are leads to check. DDBY never deletes or reverses a flagged payment.
- **Briefings** compares the last completed UTC week or month with the preceding period where available. Weeks start on Monday. A missing or incomplete import can change the interpretation.
- **Ask DDBY** looks up cash flow and category totals locally for “this month”, “last month”, “last week”, a named month like “November 2026” or a month like “2026-11”. Optional model interpretation supports broader questions about recent cash flow.

### Planning

**Calendar** starts from included checking, savings and cash balances. It projects the next 90 UTC days from recent repeating income and expenses across all accounts in the selected currency. It uses the latest amount, stops projecting a series after a missed date and leaves out one-time activity. Adjust starting cash to explore a different balance. Select a marked day to see its events. A credit card purchase can occur before cash actually leaves your bank.

**Budgets & goals** stores recurring monthly limits by category and currency, plus savings targets and manually updated progress. Edit and save under the same name to update a target. Changing the name creates a separate target.

**What if?** starts with the most recent prior month of activity. Adjust income, spending, a purchase, invested assets or a personal independence target. Runway divides cash after the purchase by monthly expenses. Time to target divides the investment gap by projected monthly savings and rounds up. These illustrative calculations ignore returns, inflation and taxes. They do not change your ledger or persist after leaving the page.

### Optional AI

AI starts off and works independently of MCP. Set it up under **Settings → AI assistance**. Review names the provider before you send a request.

#### ChatGPT subscription

Eligible Plus and Pro users can [authorize ChatGPT plan usage](https://developers.openai.com/siwc/token-sharing-open-source/) in this browser. Requests count toward your plan or credits. DDBY does not retry failed plan requests with a paid API key.

1. Open **Settings → AI assistance** at your usual DDBY address over HTTPS or a trusted private network. Choose **Continue with ChatGPT** and approve plan usage. If the browser blocks the new tab, select **ChatGPT sign-in tab**.
2. On Unraid or another remote server, the browser may report that it cannot connect to `127.0.0.1`. Copy the **entire address** from that tab, paste it into **Callback URL** in the original Settings tab and select **Finish sign-in**. Use only the URL from your own sign-in. Treat it as a secret. If ten minutes have passed, cancel and start again. DDBY verifies the response and loads your models. Select a model and choose **Use ChatGPT plan**.

   OpenAI documents a [loopback callback](https://developers.openai.com/siwc/token-sharing-open-source/sign-in) with a local listener. DDBY receives it automatically when opened at `http://127.0.0.1:3001` (or your configured port). The manual paste option is a DDBY workaround for remote installations. It requires the browser to keep the full redirect address visible. Signing in sends no ledger data.
3. Open **Review → Ask DDBY**. Check for **Using ChatGPT plan** before choosing AI interpretation. You can [manage usage in ChatGPT](https://chatgpt.com/settings/usage).
4. **Disconnect** attempts to revoke the session, removes local tokens and restores shared AI for this browser. If revocation fails or you lose browser storage, revoke access in ChatGPT settings.

Each browser profile stores a random DDBY identifier that gives access to its connection. Anyone using that profile can use the plan. Disconnect before clearing site data. The server stores OAuth credentials in owner-only plaintext files under `chatgpt/` beside the SimpleFIN access file. Protect the server and backups. Use the same browser profile and DDBY address for Review.

#### Shared API keys and Ollama

Choose **Set up AI** to use Ollama on the same host as DDBY, the OpenAI API or the Claude API. Enter a model name and, for either API, a key. Saving makes no model calls. API requests can incur separate charges.

Anyone with dashboard access can change shared connections. DDBY saves the shared model and any key in an owner-only plaintext file named `ai-settings.json` beside the SimpleFIN access file. **Turn off shared AI** removes this file. A personal ChatGPT connection takes precedence in its browser.

For a custom endpoint, set the following variables and restart DDBY. Any nonempty variable in this table makes shared AI settings read-only in the dashboard. Remove all three and restart to resume using any previously saved settings.

| Variable | Purpose |
| --- | --- |
| `DDBY_CHAT_URL` | Full endpoint such as `http://127.0.0.1:11434/api/chat` for Ollama or an HTTPS endpoint ending in `/v1/chat/completions` |
| `DDBY_MODEL` | Model name available at that endpoint |
| `DDBY_API_KEY` | Optional bearer credential, kept on the server |

The model server must be running and reachable from DDBY. Inside Docker, loopback points to the DDBY container. Use the model service's private network address instead. Use trusted providers and protect the dashboard. Anyone with dashboard access can request model calls, which may incur charges.

**AI suggest** sends the normalized merchant text, which can still contain sensitive bank text, and a fixed list of categories. The model cannot write to the ledger. **Include an AI interpretation** sends the question, the weekly summary and up to 12 monthly reports including category names and totals. It excludes raw transactions, account credentials and balances. Check generated text against the recorded figures. The local lookup works with AI disabled.

### Optional notifications

Set `DDBY_BRIEFING=weekly` or `monthly` and one or more destinations below. DDBY attempts delivery at startup and checks hourly. It sends aggregate income, spending, net cash flow, the spending comparison when available and an alert count for the last completed period. Use private destinations. No outgoing messages are enabled by default.

| Destination | Configuration |
| --- | --- |
| Generic webhook | `DDBY_WEBHOOK_URL` receives a JSON object with a `message` string |
| Discord | `DDBY_DISCORD_URL` is the private webhook URL. Mentions are disabled. |
| ntfy | `DDBY_NTFY_URL` includes the topic. Set `DDBY_NTFY_TOKEN` for bearer authentication. |
| Email | Set `DDBY_SMTP_ADDR` to a host and port such as `smtp.example.org:587`, plus `DDBY_EMAIL_FROM` and `DDBY_EMAIL_TO`. STARTTLS is required. For authentication set `DDBY_SMTP_USER` and `DDBY_SMTP_PASSWORD`. |

Successful deliveries are recorded by channel and period in SQLite. Failed channels retry hourly. A crash between sending and recording a delivery can cause a duplicate. Changing the destination of an already delivered channel takes effect next period.

### Dashboard and mobile installation

In **Overview**, choose **Customize dashboard** to drag sections by their handles, move them with the arrows or hide them. Expand **Arrange balance cards** to reorder net worth, assets and liabilities within the balances section. **Reset layout** restores the original order and shows all sections. Preferences stay in this browser. On a phone, open the menu for Review, Planning and Sync activity. Install the app from the browser's install menu or Add to Home Screen over HTTPS or localhost. The offline screen lets you retry when the server becomes reachable. The service worker does not cache ledger responses.

## Scheduling and backups

These features are off by default. Set environment variables on the server or container and restart it.

- `SYNC_INTERVAL=6h` checks for a due sync at startup and once a minute. The minimum interval is one hour. Manual and scheduled sync attempts reset the timer. History requests do not. DDBY limits each ledger to 24 SimpleFIN account requests in a rolling 24 hours, counting failures, redirects and chunks. Other apps using the same SimpleFIN account have separate usage. Leave room for retries and history imports.
- **Sync activity** shows the 50 latest runs and when each imported account was last received during a sync. Recording begins after the upgrade. A partial run can save data. Check SimpleFIN Bridge for connection problems. The overview checks for changes once a minute while the tab is visible.
- `DAILY_BACKUP_DIR=/app/data/daily` creates a verified SQLite backup on startup and checks hourly for a new UTC day. Use a dedicated writable directory that supports hard links. DDBY removes files named `ddby-YYYY-MM-DD.sqlite` older than the latest 14 calendar days in that directory. For protection against drive failure, mount a separate backup location.

For a one-time backup while DDBY runs, use `docker exec ddby /app/ddby backup` or locally `./bin/ddby backup`. The command prints the path under the database's `backups` directory. You may supply an unused destination filename. Backups contain private financial data including rules and settings. Keep the SimpleFIN access file separately.

### Restore on Unraid

1. Stop the DDBY container. Keep the original database and its WAL and SHM files together and untouched.
2. Copy the chosen backup to a fresh filename such as `restored.sqlite` under the mounted appdata directory. Give the container user read and write access. Set `DATABASE_PATH=/app/data/restored.sqlite`. Temporarily unset `SYNC_INTERVAL` and `DAILY_BACKUP_DIR`.
3. Start DDBY and check balances, categories and snapshot history. To roll back, stop DDBY and switch the path back to the original file. Restore the schedule and backup settings once satisfied.

## Connect an MCP client

DDBY offers eight read-only tools. They read the same ledger as the dashboard. They cannot sync, modify categories or retrieve the SimpleFIN access file. Clients can see financial records and may send them to their model provider. Connect only trusted clients.

| Tool | Result |
| --- | --- |
| `accounts` | Account keys, balances, settings and tracked totals |
| `transactions` | 50 rows per page with optional `account`, `currency`, `month`, `direction`, `search`, `category` and `offset` filters |
| `card_benefits` | Credit card benefits with the amount used and remaining, with an optional `owner` filter |
| `category_rules` | Merchant phrases in matching order |
| `insights` | Monthly totals, category spending and possible recurring expenses |
| `net_worth_history` | Snapshot IDs, timestamps and totals |
| `subscriptions` | Confirmed, possible and dismissed subscriptions with amount, cadence and yearly cost |
| `net_worth_changes` | Account contributions for snapshot IDs `from` and `to` |

### Local stdio

Start the updated web server once to initialize the schema. Then configure your client to launch the binary with the argument `mcp` and an absolute `DATABASE_PATH`. The web server can be stopped for this mode. A client on the same Docker host can instead run the following configuration while the container is running. Use `-i` without a TTY.

```json
{
  "mcpServers": {
    "ddby": {
      "command": "docker",
      "args": ["exec", "-i", "ddby", "/app/ddby", "mcp"]
    }
  }
}
```

### Remote Streamable HTTP

Open **Settings → Agent access** and select **Create token**. The change applies immediately. DDBY shows the token once, with the address and steps for Claude Code, Codex, Skishes and other agents. Copy it before you leave the page. **Create new token** replaces it and disconnects agents that use the old one. **Turn off** disables the HTTP endpoint.

DDBY stores only a hash of the token, in `mcp-token` next to the SimpleFIN access file. The token only protects MCP. The dashboard and its API still trust the LAN, so anyone who can open the dashboard can also create or replace the token.

Agents send the header `Authorization: Bearer <your token>` to `/mcp` on the server. Plain HTTP does not encrypt the token, so use Tailscale or a private TLS reverse proxy. A proxy that is only for agents should forward the exact `/mcp` route and preserve the authorization header.

To manage the token on the server instead, set `MCP_TOKEN` to a private random value of at least 32 characters, for example the output of `openssl rand -hex 32`, and restart DDBY. It takes priority over a token from Settings, which then cannot change it.

Ask your client to list the tools, then try “Show my last three months of cash flow by currency.” An AI client can suggest rules for unmatched transactions. You decide which rules to enter in DDBY.

## Local development

### Requirements

- Go 1.27.4 or newer
- Node.js 22.13 or newer
- A [SimpleFIN Bridge](https://bridge.simplefin.org/) account and setup token only for live imports

### Setup

```sh
npm ci
# Optional alternative to setup in Settings
npm run setup:simplefin
```

To run locally with hot reload, start the Go API server in one terminal and the Vite dev server (which proxies `/api` to Go) in another:

```sh
npm run dev:api
npm run dev
```

Open the URL that Vite prints (normally http://localhost:5173). The Go API listens on 127.0.0.1:3001 by default. Both processes read `PORT` from the environment or `.env`.

For a single-binary production build:

```sh
npm run build
npm run build:server
./bin/ddby
```

To build the Docker image locally:

```sh
docker build --build-arg APP_VERSION="$(git rev-parse --short=7 HEAD)" -t ddby .
```

For the single binary, open http://127.0.0.1:3001. Environment variables can also be placed in the ignored `.env` file. Do not commit credentials.

## Using it

1. Click **Sync accounts** to request approximately the most recent month of transactions and current account balances.
2. Click **Import previous month** to request one additional month before the oldest requested date, with a five-day overlap. Repeat as desired. **Go back in time** shows the next request dates in UTC, including the overlap. A partial sync with usable accounts is enough to start. If all your syncs before this update had warnings, run **Sync accounts** once to record a range. Under **View requested date ranges**, partial requests appear first. Select **Retry** after fixing the connection to request the same dates again. Complete means that SimpleFIN returned no warnings. Banks differ in how far back they provide data, so a successfully requested range is not a guarantee that the institution supplied every transaction.
3. Later syncs overlap the latest request by five days and catch up to the present. Larger gaps are split into requests shorter than SimpleFIN Bridge's 90-day limit. Each sync looks back at least 14 days so long-running holds are seen. Transactions are upserted by account and transaction ID, so overlap does not create duplicates.
   Syncs also request pending transactions. They are stored with a pending flag and shown at the top of **Transactions**. Each sync replaces an account's pending transactions with SimpleFIN's current list: one that posts under the same ID becomes a posted transaction, and one that posts under a new ID (or is dropped by the bank) is removed in favor of the posted version. Pending transactions do not affect balances or net worth, which come from the balances SimpleFIN reports. Banks that do not support pending transactions simply return none.
4. Open **Transactions** to search descriptions or filter by account, money in/out, and UTC month. The table is paginated. Balances are shown per currency; totals are not converted between currencies.

## Spending on Overview

**Spend by category** ranks posted expenses across all accounts. Select a category to see its transactions. **Spending** compares cumulative totals by UTC day. Both cards start with the latest month of posted activity. **Monthly activity** shows income and spending for the last 12 calendar months. Point at a month to see its amounts, or select it to keep it in view and open its transactions. Faded columns mark the month in progress and months that were only partly imported. All three cards keep currencies separate. Use **Customize dashboard** to hide or move them.

For a month in progress, the two amounts above the chart cover the same number of days. The comparison line continues through the rest of the earlier month when available. Completed months use their full totals. When a month starts late in your imported history, the lines align by elapsed days from each available start date. Check the dates above each line. DDBY omits the difference until both months start on day one. Use **Import previous month** to request earlier transactions if available. Pending charges, transfers and positive amounts are excluded, just as in Insights.

## Manage accounts and net worth

Open **Accounts** to classify each connected account or add an account manually. New accounts need review and are excluded from tracked net worth until you classify them. You can exclude any account, for example a duplicate. For a credit card or loan, choose whether SimpleFIN reports money owed as a positive or negative amount. DDBY converts that convention into a signed contribution, so a credit or overpayment can increase net worth.

The overview shows tracked net worth, positive contributions as assets and credits, and negative contributions as liabilities. The totals include only classified, included accounts and keep currencies separate. They do not include assets or debts you have not added.

To correct a balance, choose **Manual balance** for the account. Enter a positive amount for an asset or credit and a negative amount for money owed. The manual value remains fixed across syncs until you change it or select **SimpleFIN balance** again. DDBY keeps and shows the original SimpleFIN balance separately. Account settings also remain in place when transactions and balances sync.

To track a balance SimpleFIN does not provide, select **Add manual account** on the Accounts page. Enter a signed current balance and update it as needed. A manual account has no imported transactions and stays separate from connected accounts. Exclude duplicate connected accounts from tracked net worth to avoid counting the same assets twice. You can edit or delete manual accounts from the Accounts page.

## Net worth history

The overview shows tracked net worth over time. DDBY records a snapshot when you sync, import history, or change an account or its settings. Each snapshot preserves the balances and account settings used for that calculation. The chart shows the last snapshot of each day in your local time and keeps currencies separate.

History begins when DDBY first records a snapshot. Earlier account balances were overwritten, so DDBY cannot reconstruct a past net worth from the existing data. A point reflects the latest balance DDBY knew when it was recorded, which may be older than the recording date. Account inclusion and classification changes affect future snapshots rather than rewriting previous ones, so they can create changes in the line. Removing a manual account does not remove its past snapshots.

SimpleFIN Bridge expects 24 or fewer account requests per day; each sync or month of history can consume one or more requests. A request can take several minutes, including time spent following SimpleFIN redirects. If some connections fail, accounts that synced are still saved and the failing connections are listed; the range is not recorded, so the next sync requests it again. If nothing could be synced, the error is shown. A long sync may save earlier successful chunks even if a later one fails. Posted transactions that disappear or receive a new ID upstream are not automatically deleted or matched.

The default local database is `data/ledger.sqlite` (plus SQLite's temporary WAL files). Set `DATABASE_PATH` to change it; keep the database and its directory private, and use a SQLite-aware backup when the app is running. The access file and database are ignored by Git.

Run `go test ./...` and `npm test` to exercise the backend, chart and transaction behavior. Run `bash scripts/test-container.sh ddby` after a local Docker build to verify persistence and restore using synthetic data. SimpleFIN's [protocol](https://www.simplefin.org/protocol.html) and [developer guide](https://beta-bridge.simplefin.org/info/developers) describe the upstream response and limits.
