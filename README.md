# DDBY

A local-first personal finance dashboard. DDBY (dollar-dollar bills, y’all) reads accounts and transactions (posted and pending) through SimpleFIN, saves them in SQLite, and serves a Vue SPA from a single static Go binary. No bank credentials are entered into the site.

## Docker and Unraid deployment

DDBY publishes a minimal multi-architecture `FROM scratch` Docker image (`linux/amd64` and `linux/arm64`) to GitHub Container Registry at `ghcr.io/lancewilhelm/ddby`. The image contains the static Go binary (`/app/ddby`) with the embedded Vue 3 web app and CA certificates. All persistent data (the SQLite database and the SimpleFIN access file) lives under `/app/data`.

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

**Fresh setup:** Create a setup token in [SimpleFIN Bridge](https://bridge.simplefin.org/), and then claim it inside the running container:

```sh
docker exec -it ddby /app/ddby claim
```

Paste the setup token at the prompt and press Enter. The token stays hidden while you paste, and DDBY writes the access URL to `/app/data/simplefin-access` with owner-only permissions. For non-interactive setup, pass `SIMPLEFIN_SETUP_TOKEN` to `ddby claim`, or set `SIMPLEFIN_ACCESS_URL` as an environment variable on the container.

**Migrating an existing local install:** Stop the container, copy your existing `data/ledger.sqlite` (plus `ledger.sqlite-wal` and `ledger.sqlite-shm` if present) and `.local/simplefin-access` into `/mnt/user/appdata/ddby/` (as `ledger.sqlite` and `simplefin-access`), check that the files are owned by the container user (`99:100` with `--user 99:100`, or `1001:1001` with the default user), and start the container again.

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

## Local development

### Requirements

- Go 1.27 or newer
- Node.js 22.13 or newer
- A [SimpleFIN Bridge](https://bridge.simplefin.org/) account and setup token

### Setup

```sh
npm install
npm run setup:simplefin
```

To run locally with hot reload, start the Go API server in one terminal and the Vite dev server (which proxies `/api` to Go) in another:

```sh
npm run dev:api
npm run dev
```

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

Open http://127.0.0.1:3001. Environment variables can also be placed in the ignored `.env` file. Do not commit credentials.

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

The default local database is `data/ledger.sqlite` (plus SQLite's temporary WAL files). Set `DATABASE_PATH` to change it; keep the database and its directory private, and use a SQLite-aware backup when the app is running. The access file and database are ignored by Git.

Run `go test ./...` and `npm test` to exercise the backend and chart behavior. SimpleFIN's [protocol](https://www.simplefin.org/protocol.html) and [developer guide](https://beta-bridge.simplefin.org/info/developers) describe the upstream response and limits.
