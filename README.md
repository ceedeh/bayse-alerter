# bayse-alerter

A small Go service that watches Bayse markets, evaluates price-alert rules, and persists
**edge-triggered** alerts to Postgres — firing each alert exactly once on the transition into the
triggered state, never again while it holds.

## Contents

- [How it works](#how-it-works)
- [Run it](#run-it)
- [Create rules (example)](#create-rules-example)
- [Run the tests](#run-the-tests)
- [Design decisions](#design-decisions)
- [Once-only firing guarantee](#once-only-firing-guarantee)
- [Assumptions](#assumptions)
- [What I'd add with more time](#what-id-add-with-more-time)

## How it works

```
                       POST /rules
  client ────────────────────────────▶  api (go-chi)
                                          │  1. resolve+validate slug via Bayse
                                          │  2. structural validation (validator)
                                          ▼  3. persist rules
                                        Postgres  ◀───────────┐
                                          ▲                    │ writes alert rows
        poll loop (every POLL_INTERVAL)   │                    │
  poller ─┬─ load enabled rules ──────────┘                    │
          ├─ group by event slug, fetch event → per-outcome prices
          ├─ Evaluate(rule, state) ── pure edge-trigger logic  │
          └─ on transition → alerter.Fire ─────────────────────┘ (atomic)
```

## Run it

**One command** brings up Postgres + the service:

```bash
cp .example.env .env      # then set BAYSE_PUBLIC_KEY in .env
docker compose up --build
```

The app applies its migrations on startup and begins polling. The HTTP API listens on `:3000`
(override with `PORT`). Health check: `GET /health`.

Create a read-only public key at **app.bayse.markets/settings/api-keys** (or More → Account Settings
→ API Keys). Read endpoints need only the public key — no funded balance or write access.

### Configuration (env)

| Var                   | Default                          | Notes                                                 |
| --------------------- | -------------------------------- | ----------------------------------------------------- |
| `PORT`                | `3000`                           | HTTP port                                             |
| `DB_HOST`             | `localhost`                      | set to `postgres` inside compose (done automatically) |
| `DB_PORT`             | `5432`                           |                                                       |
| `DB_USER` / `DB_PASS` | — (required)                     |                                                       |
| `DB_NAME`             | `bayse-alerter`                  |                                                       |
| `POLL_INTERVAL`       | `15`                             | seconds between poll ticks                            |
| `BAYSE_PUBLIC_KEY`    | — (required)                     | sent as the `X-Public-Key` header                     |
| `BAYSE_API_URL`       | `https://relay.bayse.markets/v1` | Bayse read API base                                   |

Secrets come only from the environment; `.env` is gitignored.

## Create rules (example)

`POST /rules` takes an event slug and one or more rules. The slug is resolved against Bayse to
validate the event and its markets/outcomes before anything is persisted.

Requests and responses use **camelCase** JSON (the database uses snake_case internally).

```bash
curl -sX POST localhost:3000/rules \
  -H 'Content-Type: application/json' \
  -d '{
    "eventSlug": "will-btc-hit-100k-2026",
    "rules": [
      { "marketId": "m_abc", "outcome": "YES", "type": "threshold",
        "direction": "above", "target": 60 },
      { "marketId": "m_abc", "outcome": "YES", "type": "percent_move",
        "direction": "either", "percent": 10, "windowSeconds": 900 }
    ]
  }'
```

Every response uses a consistent envelope: `{ "success": bool, "message": string, "data": any }`.

**Success** → `201 Created`:

```json
{
  "success": true,
  "message": "rules created",
  "data": {
    "eventSlug": "will-btc-hit-100k-2026",
    "createdRuleIds": ["3f2c…", "a91b…"]
  }
}
```

**Rule types**

- `threshold` — `direction` is `above` or `below`; `target` is the price in cents `[0,100]`.
- `percent_move` — `direction` is `up`, `down`, or `either`; `percent` is the magnitude and
  `windowSeconds` the rolling window.

**Errors** carry `success: false`, a human-readable `message`, and `data: null` (except validation,
whose `data` holds the offending fields):

| Status | When                                                           |
| ------ | -------------------------------------------------------------- |
| `400`  | invalid JSON, missing `eventSlug`, or unknown slug             |
| `422`  | malformed rule(s) — `data.fields[]` lists each offending field |
| `409`  | an identical rule already exists (rules are deduplicated)      |
| `502`  | Bayse API unreachable                                          |

```json
{
  "success": false,
  "message": "invalid rules",
  "data": {
    "fields": [
      {
        "index": 0,
        "field": "direction",
        "message": "must be 'above' or 'below' for threshold rules"
      }
    ]
  }
}
```

## Run the tests

```bash
go test ./...                 # unit tests (validator, alerter, poller, api) — no Docker needed
go test -tags e2e ./e2e/...   # full-stack e2e against real Postgres — requires Docker
```

The unit suite centers on the firing logic: given a sequence of prices it asserts a rule fires
exactly once on the correct tick, re-arms when the condition clears, and re-fires on the next
crossing. The e2e test drives the real HTTP endpoint + poller against a Postgres container and a
stubbed Bayse API, asserting exactly one alert row per transition.

## Design decisions

- **Pure evaluation core.** `validator.Evaluate(rule, marketState)` has no DB, network, or clock —
  all inputs are passed in. This is what makes the edge-trigger logic trivially testable and keeps
  the firing rules in one small, readable place.
- **Interfaces at the consumer, swappable storage.** Each package (`api`, `poller`, `alerter`)
  declares the narrow interface it needs; the Postgres repositories satisfy them and `main.go`
  injects the implementations. Nothing imports a concrete peer, so swapping Postgres for another
  engine means only adding a new repository package under `db/`.
- **Storage split by concern.** `db/db.go` holds just the connection (`*pgxpool.Pool`);
  `db/postgres/migrations` embeds and applies the SQL; `db/postgres/repositories` has one file per
  aggregate — `rules.go`, `alerts.go`, `observations.go` — each defining its own repository.
- **Domain types live in `db/models`.** Shared types (`Rule`, `Alert`, `Observation`, enums) and the
  `ErrDuplicateRule` sentinel sit in their own package so consumers depend on the abstraction, not a
  repository. IDs are UUIDs, minted by Postgres via `gen_random_uuid()`.
- **Percent-move uses our own observations.** Each tick records a price sample; percent-move rules
  compare against the oldest sample inside their window. This keeps evaluation deterministic and
  self-contained rather than depending on Bayse's history granularity.
- **Small dependencies.** `go-chi` (router), `pgx` (Postgres), `google/uuid`. Migrations are
  embedded via `//go:embed` and applied on startup — no external migration tool.

## Once-only firing guarantee

Two layers, so a duplicate can't slip through:

1. **State machine.** Every rule carries a persisted `state` (`armed` / `triggered`). `Evaluate`
   fires only on `armed → triggered`, holds while the condition stays true, and re-arms on
   `triggered → armed` when it clears.
2. **Atomic write.** The alerts repository's `FireAlert` runs one transaction that flips
   `state armed → triggered` **and** inserts the alert row, guarded by
   `WHERE id = $1 AND state = 'armed'`. If a concurrent or duplicate tick already flipped it, zero
   rows are affected and no alert is written. The state transition and the alert insert are therefore
   inseparable.

## Assumptions

- **Prices are in cents `[0,100]`** (matching "YES crosses above 60¢"). The Bayse client normalizes
  values that look like probabilities (`[0,1]`) by scaling ×100.
- **`BAYSE_API_URL` defaults to `https://relay.bayse.markets/v1`.** The client reads
  `GET /pm/events/slug/{slug}?currency=USD`, which returns each market's `outcome1/2Label` and
  `outcome1/2Price` (probabilities in `[0,1]`, normalized to cents). The poller reads prices straight
  from that event response — no separate ticker call needed.
- **Outcome labels are matched case-insensitively** and stored in the API's canonical form
  (e.g. a rule submitted with `"yes"` is persisted as `"Yes"`), so price lookups line up.
- The `/rules` endpoint is **unauthenticated** — the `X-Public-Key` is only for calling Bayse.

## What I'd add with more time

- **Auth on `/rules`** (a shared secret / API key middleware) so rule creation isn't open.
- **Cooldown / hysteresis** to avoid rapid re-fires when a price oscillates around a threshold.
- **Bayse price-history endpoint** as an alternative source for percent-move baselines (vs. relying
  on locally recorded samples), plus backfill on startup.
- **Rule management endpoints** (list / disable / delete) and pagination.
- **Metrics & structured tracing** on poll ticks and fires; a dead-letter path for repeated Bayse
  failures.
- **Notification sinks** (webhook/email) beyond persisting the alert row.

```

```
