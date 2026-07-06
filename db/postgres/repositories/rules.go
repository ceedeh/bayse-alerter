package repositories

import (
	"context"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/ceedeh/bayse-alerter/db/models"
)

type Rules struct {
	pool *pgxpool.Pool
}

func NewRules(pool *pgxpool.Pool) *Rules {
	return &Rules{pool: pool}
}

func (r *Rules) CreateRules(ctx context.Context, eventSlug string, rules []models.Rule) ([]uuid.UUID, error) {
	ids := make([]uuid.UUID, 0, len(rules))
	for _, rule := range rules {
		var id uuid.UUID
		err := r.pool.QueryRow(ctx, `
			INSERT INTO rules (event_slug, market_id, outcome, rule_type, direction, target_price, percent, window_seconds)
			VALUES ($1,$2,$3,$4,$5,$6,$7,$8)
			RETURNING id`,
			eventSlug, rule.MarketID, rule.Outcome, rule.Type, rule.Direction,
			rule.TargetPrice, rule.Percent, rule.WindowSeconds,
		).Scan(&id)
		if err != nil {
			var pgErr *pgconn.PgError
			if errors.As(err, &pgErr) && pgErr.Code == "23505" {
				return nil, models.ErrDuplicateRule
			}
			return nil, fmt.Errorf("insert rule: %w", err)
		}
		ids = append(ids, id)
	}
	return ids, nil
}

func (r *Rules) ListEnabledRules(ctx context.Context) ([]models.Rule, error) {
	rows, err := r.pool.Query(ctx, `
		SELECT id, event_slug, market_id, outcome, rule_type, direction, target_price, percent, window_seconds, enabled, state, created_at, updated_at
		FROM rules WHERE enabled = true
		ORDER BY id`)
	if err != nil {
		return nil, fmt.Errorf("query rules: %w", err)
	}
	defer rows.Close()

	var out []models.Rule
	for rows.Next() {
		var rule models.Rule
		if err := rows.Scan(
			&rule.ID, &rule.EventSlug, &rule.MarketID, &rule.Outcome, &rule.Type, &rule.Direction,
			&rule.TargetPrice, &rule.Percent, &rule.WindowSeconds, &rule.Enabled, &rule.State,
			&rule.CreatedAt, &rule.UpdatedAt,
		); err != nil {
			return nil, fmt.Errorf("scan rule: %w", err)
		}
		out = append(out, rule)
	}
	return out, rows.Err()
}

func (r *Rules) ReArm(ctx context.Context, ruleID uuid.UUID) error {
	_, err := r.pool.Exec(ctx,
		`UPDATE rules SET state=$1, updated_at=now() WHERE id=$2`, models.StateArmed, ruleID)
	if err != nil {
		return fmt.Errorf("re-arm rule %s: %w", ruleID, err)
	}
	return nil
}
