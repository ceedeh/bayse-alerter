package poller

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/ceedeh/bayse-alerter/db/models"
	"github.com/ceedeh/bayse-alerter/engine/validator"
)

type fakeStore struct {
	rules map[uuid.UUID]*models.Rule
	obs   map[string][]models.Observation
	fires map[uuid.UUID]int
}

func newFakeStore(rules ...*models.Rule) *fakeStore {
	m := map[uuid.UUID]*models.Rule{}
	for _, r := range rules {
		m[r.ID] = r
	}
	return &fakeStore{rules: m, obs: map[string][]models.Observation{}, fires: map[uuid.UUID]int{}}
}

func key(marketID, outcome string) string { return marketID + "|" + outcome }

func (f *fakeStore) ListEnabledRules(context.Context) ([]models.Rule, error) {
	out := make([]models.Rule, 0, len(f.rules))
	for _, r := range f.rules {
		out = append(out, *r)
	}
	return out, nil
}

func (f *fakeStore) RecordObservation(_ context.Context, marketID, outcome string, price float64) error {
	k := key(marketID, outcome)
	f.obs[k] = append([]models.Observation{{MarketID: marketID, Outcome: outcome, Price: price, ObservedAt: time.Now()}}, f.obs[k]...)
	return nil
}

func (f *fakeStore) RecentObservations(_ context.Context, marketID, outcome string, _ time.Time) ([]models.Observation, error) {
	return f.obs[key(marketID, outcome)], nil
}

func (f *fakeStore) ReArm(_ context.Context, ruleID uuid.UUID) error {
	if r := f.rules[ruleID]; r != nil {
		r.State = models.StateArmed
	}
	return nil
}

func (f *fakeStore) Fire(_ context.Context, rule models.Rule, _, _ float64) (bool, error) {
	r := f.rules[rule.ID]
	if r == nil || r.State == models.StateTriggered {
		return false, nil
	}
	r.State = models.StateTriggered
	f.fires[rule.ID]++
	return true, nil
}

type scriptedPrices struct {
	prices map[string]map[string]map[string]float64 // slug -> market -> outcome -> price
	errs   map[string]error                         // slug -> error
}

func (s *scriptedPrices) EventPrices(_ context.Context, slug string) (map[string]map[string]float64, error) {
	if e := s.errs[slug]; e != nil {
		return nil, e
	}
	return s.prices[slug], nil
}

func quietLogger() *slog.Logger {
	return slog.New(slog.NewTextHandler(io.Discard, nil))
}

func thresholdRule(id uuid.UUID, slug, marketID string) *models.Rule {
	return &models.Rule{ID: id, EventSlug: slug, MarketID: marketID, Outcome: "YES", Type: models.RuleThreshold,
		Direction: models.DirectionAbove, TargetPrice: 60, State: models.StateArmed, Enabled: true}
}

func TestPoller_FiresOnceAcrossPlateauAndReArms(t *testing.T) {
	id := uuid.New()
	store := newFakeStore(thresholdRule(id, "evt", "m1"))
	prices := &scriptedPrices{prices: map[string]map[string]map[string]float64{}, errs: map[string]error{}}
	p := New(store, prices, store, validator.New(), store, time.Minute, time.Now, quietLogger())

	ctx := context.Background()
	series := []float64{58, 61, 62, 55, 63}
	for _, price := range series {
		prices.prices["evt"] = map[string]map[string]float64{"m1": {"YES": price}}
		p.Tick(ctx)
	}

	if got := store.fires[id]; got != 2 {
		t.Fatalf("expected exactly 2 fires (initial + re-fire), got %d", got)
	}
}

func TestPoller_EventErrorDoesNotBlockOtherEvents(t *testing.T) {
	goodID, badID := uuid.New(), uuid.New()
	store := newFakeStore(thresholdRule(goodID, "good", "m1"), thresholdRule(badID, "bad", "m2"))

	prices := &scriptedPrices{
		prices: map[string]map[string]map[string]float64{"good": {"m1": {"YES": 61}}},
		errs:   map[string]error{"bad": errors.New("upstream 503")},
	}
	p := New(store, prices, store, validator.New(), store, time.Minute, time.Now, quietLogger())

	p.Tick(context.Background())

	if store.fires[goodID] != 1 {
		t.Fatalf("healthy event should have fired once, got %d", store.fires[goodID])
	}
	if store.fires[badID] != 0 {
		t.Fatalf("erroring event should not fire, got %d", store.fires[badID])
	}
}

func TestPoller_RunStopsOnContextCancel(t *testing.T) {
	store := newFakeStore(thresholdRule(uuid.New(), "evt", "m1"))
	prices := &scriptedPrices{
		prices: map[string]map[string]map[string]float64{"evt": {"m1": {"YES": 50}}},
		errs:   map[string]error{},
	}
	p := New(store, prices, store, validator.New(), store, 10*time.Millisecond, time.Now, quietLogger())

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { p.Run(ctx); close(done) }()

	cancel()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("Run did not return after context cancel")
	}
}
