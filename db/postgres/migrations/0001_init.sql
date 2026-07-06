CREATE TABLE IF NOT EXISTS rules (
    id             UUID        PRIMARY KEY DEFAULT gen_random_uuid(),
    event_slug     TEXT        NOT NULL,
    market_id      TEXT        NOT NULL,
    outcome        TEXT        NOT NULL,
    rule_type      TEXT        NOT NULL,
    direction      TEXT        NOT NULL DEFAULT '',
    target_price   NUMERIC     NOT NULL DEFAULT 0,
    percent        NUMERIC     NOT NULL DEFAULT 0,
    window_seconds INTEGER     NOT NULL DEFAULT 0,
    enabled        BOOLEAN     NOT NULL DEFAULT true,
    state          TEXT        NOT NULL DEFAULT 'armed',
    created_at     TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at     TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE UNIQUE INDEX IF NOT EXISTS rules_dedup_idx
    ON rules (event_slug, market_id, outcome, rule_type, direction, target_price, percent, window_seconds);

CREATE TABLE IF NOT EXISTS price_observations (
    id          UUID        PRIMARY KEY DEFAULT gen_random_uuid(),
    market_id   TEXT        NOT NULL,
    outcome     TEXT        NOT NULL,
    price       NUMERIC     NOT NULL,
    observed_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE INDEX IF NOT EXISTS price_observations_lookup_idx
    ON price_observations (market_id, outcome, observed_at DESC);

CREATE TABLE IF NOT EXISTS alerts (
    id             UUID        PRIMARY KEY DEFAULT gen_random_uuid(),
    rule_id        UUID        NOT NULL REFERENCES rules (id) ON DELETE CASCADE,
    event_slug     TEXT        NOT NULL,
    market_id      TEXT        NOT NULL,
    outcome        TEXT        NOT NULL,
    observed_price NUMERIC     NOT NULL,
    trigger_value  NUMERIC     NOT NULL,
    triggered_at   TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE INDEX IF NOT EXISTS alerts_rule_idx ON alerts (rule_id);
