package poller

import (
	"context"
	"log/slog"
	"time"

	"github.com/google/uuid"

	"github.com/ceedeh/bayse-alerter/db/models"
	"github.com/ceedeh/bayse-alerter/engine/validator"
)

type (
	RuleSource interface {
		ListEnabledRules(ctx context.Context) ([]models.Rule, error)
		ReArm(ctx context.Context, ruleID uuid.UUID) error
	}

	PriceClient interface {
		EventPrices(ctx context.Context, slug string) (map[string]map[string]float64, error)
	}

	ObservationStore interface {
		RecordObservation(ctx context.Context, marketID, outcome string, price float64) error
		RecentObservations(ctx context.Context, marketID, outcome string, since time.Time) ([]models.Observation, error)
	}

	Evaluator interface {
		Evaluate(rule models.Rule, st validator.MarketState) validator.EvalResult
	}

	Alerter interface {
		Fire(ctx context.Context, rule models.Rule, observedPrice, triggerValue float64) (bool, error)
	}
)

type Clock func() time.Time

type Poller struct {
	rules    RuleSource
	prices   PriceClient
	obs      ObservationStore
	eval     Evaluator
	alerter  Alerter
	interval time.Duration
	now      Clock
	log      *slog.Logger
}

func New(rules RuleSource, prices PriceClient, obs ObservationStore, eval Evaluator, alerter Alerter, interval time.Duration, now Clock, log *slog.Logger) *Poller {
	if now == nil {
		now = time.Now
	}
	if log == nil {
		log = slog.Default()
	}
	return &Poller{
		rules:    rules,
		prices:   prices,
		obs:      obs,
		eval:     eval,
		alerter:  alerter,
		interval: interval,
		now:      now,
		log:      log,
	}
}

func (p *Poller) Run(ctx context.Context) {
	ticker := time.NewTicker(p.interval)
	defer ticker.Stop()

	p.Tick(ctx)
	for {
		select {
		case <-ctx.Done():
			p.log.Info("poller shutting down")
			return
		case <-ticker.C:
			p.Tick(ctx)
		}
	}
}

func (p *Poller) Tick(ctx context.Context) {
	rules, err := p.rules.ListEnabledRules(ctx)
	if err != nil {
		p.log.Error("load rules", "err", err)
		return
	}

	bySlug := map[string][]models.Rule{}
	for _, r := range rules {
		bySlug[r.EventSlug] = append(bySlug[r.EventSlug], r)
	}

	for slug, slugRules := range bySlug {
		p.processEvent(ctx, slug, slugRules)
	}
}

func (p *Poller) processEvent(ctx context.Context, slug string, rules []models.Rule) {
	prices, err := p.prices.EventPrices(ctx, slug)
	if err != nil {
		p.log.Warn("fetch prices", "event", slug, "err", err)
		return
	}

	now := p.now()
	recorded := map[string]bool{}

	for _, rule := range rules {
		marketPrices, ok := prices[rule.MarketID]
		if !ok {
			p.log.Warn("market not in event", "event", slug, "market", rule.MarketID)
			continue
		}
		price, ok := marketPrices[rule.Outcome]
		if !ok {
			p.log.Warn("outcome not in market", "market", rule.MarketID, "outcome", rule.Outcome)
			continue
		}

		obsKey := rule.MarketID + "|" + rule.Outcome
		if !recorded[obsKey] {
			if err := p.obs.RecordObservation(ctx, rule.MarketID, rule.Outcome, price); err != nil {
				p.log.Error("record observation", "market", rule.MarketID, "err", err)
			}
			recorded[obsKey] = true
		}

		var history []models.Observation
		if rule.WindowSeconds > 0 {
			since := now.Add(-time.Duration(rule.WindowSeconds) * time.Second)
			history, err = p.obs.RecentObservations(ctx, rule.MarketID, rule.Outcome, since)
			if err != nil {
				p.log.Error("load observations", "market", rule.MarketID, "err", err)
			}
		}

		res := p.eval.Evaluate(rule, validator.MarketState{Price: price, History: history, Now: now})
		switch {
		case res.ShouldFire:
			fired, ferr := p.alerter.Fire(ctx, rule, price, res.TriggerValue)
			if ferr != nil {
				p.log.Error("fire alert", "rule", rule.ID, "err", ferr)
				continue
			}
			if fired {
				p.log.Info("alert fired", "rule", rule.ID, "market", rule.MarketID,
					"outcome", rule.Outcome, "price", price, "trigger", res.TriggerValue)
			}
		case res.NewState == models.StateArmed && rule.State == models.StateTriggered:
			if err := p.rules.ReArm(ctx, rule.ID); err != nil {
				p.log.Error("re-arm rule", "rule", rule.ID, "err", err)
			}
		}
	}
}
