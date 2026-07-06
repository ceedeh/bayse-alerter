package repositories

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/ceedeh/bayse-alerter/db/models"
)

type Alerts struct {
	pool *pgxpool.Pool
}

func NewAlerts(pool *pgxpool.Pool) *Alerts {
	return &Alerts{pool: pool}
}

func (a *Alerts) CountAlerts(ctx context.Context) (int, error) {
	var n int
	if err := a.pool.QueryRow(ctx, `SELECT count(*) FROM alerts`).Scan(&n); err != nil {
		return 0, fmt.Errorf("count alerts: %w", err)
	}
	return n, nil
}

// FireAlert flips the rule armed->triggered and inserts the alert in one
// transaction. The state guard in the WHERE clause makes it a no-op (returns
// false) if the rule was already triggered, guaranteeing once-only firing.
func (a *Alerts) FireAlert(ctx context.Context, rule models.Rule, observedPrice, triggerValue float64) (bool, error) {
	tx, err := a.pool.Begin(ctx)
	if err != nil {
		return false, fmt.Errorf("begin tx: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	tag, err := tx.Exec(ctx,
		`UPDATE rules SET state=$1, updated_at=now() WHERE id=$2 AND state=$3`,
		models.StateTriggered, rule.ID, models.StateArmed)
	if err != nil {
		return false, fmt.Errorf("flip state: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return false, nil
	}

	if _, err := tx.Exec(ctx, `
		INSERT INTO alerts (rule_id, event_slug, market_id, outcome, observed_price, trigger_value)
		VALUES ($1,$2,$3,$4,$5,$6)`,
		rule.ID, rule.EventSlug, rule.MarketID, rule.Outcome,
		observedPrice, triggerValue); err != nil {
		return false, fmt.Errorf("insert alert: %w", err)
	}

	if err := tx.Commit(ctx); err != nil {
		return false, fmt.Errorf("commit: %w", err)
	}
	return true, nil
}
