package repositories

import (
	"context"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/ceedeh/bayse-alerter/db/models"
)

type Observations struct {
	pool *pgxpool.Pool
}

func NewObservations(pool *pgxpool.Pool) *Observations {
	return &Observations{pool: pool}
}

func (o *Observations) RecordObservation(ctx context.Context, marketID, outcome string, price float64) error {
	_, err := o.pool.Exec(ctx,
		`INSERT INTO price_observations (market_id, outcome, price) VALUES ($1,$2,$3)`,
		marketID, outcome, price)
	if err != nil {
		return fmt.Errorf("insert observation: %w", err)
	}
	return nil
}

func (o *Observations) RecentObservations(ctx context.Context, marketID, outcome string, since time.Time) ([]models.Observation, error) {
	rows, err := o.pool.Query(ctx, `
		SELECT market_id, outcome, price, observed_at
		FROM price_observations
		WHERE market_id=$1 AND outcome=$2 AND observed_at >= $3
		ORDER BY observed_at DESC`,
		marketID, outcome, since)
	if err != nil {
		return nil, fmt.Errorf("query observations: %w", err)
	}
	defer rows.Close()

	var out []models.Observation
	for rows.Next() {
		var obs models.Observation
		if err := rows.Scan(&obs.MarketID, &obs.Outcome, &obs.Price, &obs.ObservedAt); err != nil {
			return nil, fmt.Errorf("scan observation: %w", err)
		}
		out = append(out, obs)
	}
	return out, rows.Err()
}
