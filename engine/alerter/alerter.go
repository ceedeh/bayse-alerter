package alerter

import (
	"context"

	"github.com/ceedeh/bayse-alerter/db/models"
)

type (
	AlertStore interface {
		FireAlert(ctx context.Context, rule models.Rule, observedPrice, triggerValue float64) (bool, error)
	}

	Alerter struct {
		store AlertStore
	}
)

func New(store AlertStore) *Alerter {
	return &Alerter{store: store}
}

func (a *Alerter) Fire(ctx context.Context, rule models.Rule, observedPrice, triggerValue float64) (bool, error) {
	return a.store.FireAlert(ctx, rule, observedPrice, triggerValue)
}
