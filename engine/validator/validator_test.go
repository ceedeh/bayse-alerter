package validator

import (
	"testing"
	"time"

	"github.com/ceedeh/bayse-alerter/db/models"
	"github.com/ceedeh/bayse-alerter/engine/bayseclient"
)

func driveSequence(v *Validator, rule models.Rule, prices []float64) []int {
	var fired []int
	for i, p := range prices {
		res := v.Evaluate(rule, MarketState{Price: p})
		if res.ShouldFire {
			fired = append(fired, i)
		}
		rule.State = res.NewState
	}
	return fired
}

func TestThresholdAbove_FiresOnceOnTransition(t *testing.T) {
	v := New()
	rule := models.Rule{Type: models.RuleThreshold, Direction: models.DirectionAbove, TargetPrice: 60, State: models.StateArmed}

	prices := []float64{58, 59, 61, 62, 63}
	fired := driveSequence(v, rule, prices)

	if len(fired) != 1 || fired[0] != 2 {
		t.Fatalf("expected exactly one fire at tick 2, got %v", fired)
	}
}

func TestThresholdAbove_ReArmsAndRefires(t *testing.T) {
	v := New()
	rule := models.Rule{Type: models.RuleThreshold, Direction: models.DirectionAbove, TargetPrice: 60, State: models.StateArmed}

	prices := []float64{61, 62, 55, 63}
	fired := driveSequence(v, rule, prices)

	want := []int{0, 3}
	if len(fired) != len(want) || fired[0] != want[0] || fired[1] != want[1] {
		t.Fatalf("expected fires at %v, got %v", want, fired)
	}
}

func TestThresholdBelow_FiresOnceOnTransition(t *testing.T) {
	v := New()
	rule := models.Rule{Type: models.RuleThreshold, Direction: models.DirectionBelow, TargetPrice: 40, State: models.StateArmed}

	prices := []float64{45, 42, 39, 38, 41, 37}
	fired := driveSequence(v, rule, prices)

	want := []int{2, 5}
	if len(fired) != len(want) || fired[0] != want[0] || fired[1] != want[1] {
		t.Fatalf("expected fires at %v, got %v", want, fired)
	}
}

func TestThresholdAbove_ExactBoundaryDoesNotFire(t *testing.T) {
	v := New()
	rule := models.Rule{Type: models.RuleThreshold, Direction: models.DirectionAbove, TargetPrice: 60, State: models.StateArmed}

	fired := driveSequence(v, rule, []float64{60, 60, 60})
	if len(fired) != 0 {
		t.Fatalf("expected no fires at exact boundary, got %v", fired)
	}
}

func TestPercentMove_Up_FiresOnce(t *testing.T) {
	v := New()
	rule := models.Rule{Type: models.RulePercentMove, Direction: models.DirectionUp, Percent: 10, WindowSeconds: 900, State: models.StateArmed}

	base := time.Date(2026, 7, 5, 12, 0, 0, 0, time.UTC)
	obsRef := models.Observation{Price: 50, ObservedAt: base}

	res1 := v.Evaluate(rule, MarketState{Price: 50, Now: base, History: []models.Observation{obsRef}})
	if res1.ShouldFire {
		t.Fatalf("tick1 should not fire")
	}
	rule.State = res1.NewState

	now2 := base.Add(5 * time.Minute)
	res2 := v.Evaluate(rule, MarketState{Price: 56, Now: now2, History: []models.Observation{
		{Price: 56, ObservedAt: now2}, obsRef,
	}})
	if !res2.ShouldFire {
		t.Fatalf("tick2 should fire on +12%% move")
	}
	rule.State = res2.NewState

	now3 := base.Add(10 * time.Minute)
	res3 := v.Evaluate(rule, MarketState{Price: 57, Now: now3, History: []models.Observation{
		{Price: 57, ObservedAt: now3}, obsRef,
	}})
	if res3.ShouldFire {
		t.Fatalf("tick3 should not fire again while condition holds")
	}
}

func TestPercentMove_Down_FiresOnDrop(t *testing.T) {
	v := New()
	rule := models.Rule{Type: models.RulePercentMove, Direction: models.DirectionDown, Percent: 10, WindowSeconds: 900, State: models.StateArmed}

	base := time.Date(2026, 7, 5, 12, 0, 0, 0, time.UTC)
	ref := models.Observation{Price: 50, ObservedAt: base}
	now := base.Add(5 * time.Minute)

	res := v.Evaluate(rule, MarketState{Price: 40, Now: now, History: []models.Observation{{Price: 40, ObservedAt: now}, ref}})
	if !res.ShouldFire {
		t.Fatalf("expected fire on -20%% move")
	}
}

func TestPercentMove_NoReference_DoesNotFire(t *testing.T) {
	v := New()
	rule := models.Rule{Type: models.RulePercentMove, Direction: models.DirectionEither, Percent: 5, WindowSeconds: 900, State: models.StateArmed}

	res := v.Evaluate(rule, MarketState{Price: 80, Now: time.Now(), History: nil})
	if res.ShouldFire {
		t.Fatalf("expected no fire without a reference price")
	}
}

func sampleEvent() bayseclient.Event {
	return bayseclient.Event{
		Slug: "evt",
		Markets: []bayseclient.Market{
			{ID: "m1", Outcome1Label: "YES", Outcome1Price: 0.5, Outcome2Label: "NO", Outcome2Price: 0.5},
		},
	}
}

func TestValidateRules_Valid(t *testing.T) {
	v := New()
	inputs := []RuleInput{
		{MarketID: "m1", Outcome: "YES", Type: "threshold", Direction: "above", Target: 60},
		{MarketID: "m1", Outcome: "NO", Type: "percent_move", Direction: "either", Percent: 10, WindowSeconds: 900},
	}
	rules, errs := v.ValidateRules("evt", inputs, sampleEvent())
	if errs != nil {
		t.Fatalf("expected no errors, got %v", errs)
	}
	if len(rules) != 2 {
		t.Fatalf("expected 2 rules, got %d", len(rules))
	}
	if rules[0].State != models.StateArmed {
		t.Fatalf("new rules must start armed")
	}
}

func TestValidateRules_Errors(t *testing.T) {
	v := New()
	inputs := []RuleInput{
		{MarketID: "m1", Outcome: "YES", Type: "threshold", Direction: "sideways", Target: 60},
		{MarketID: "m1", Outcome: "MAYBE", Type: "threshold", Direction: "above", Target: 60},
		{MarketID: "m1", Outcome: "YES", Type: "percent_move", Direction: "up", Percent: 0},
		{MarketID: "m1", Outcome: "YES", Type: "weird"},
	}
	_, errs := v.ValidateRules("evt", inputs, sampleEvent())
	if errs == nil {
		t.Fatalf("expected validation errors")
	}
	fields := map[string]bool{}
	for _, e := range errs {
		fields[e.Field] = true
	}
	for _, want := range []string{"direction", "marketId", "percent", "type"} {
		if !fields[want] {
			t.Errorf("expected an error on field %q, got %v", want, errs)
		}
	}
}

func TestValidateRules_Empty(t *testing.T) {
	v := New()
	_, errs := v.ValidateRules("evt", nil, sampleEvent())
	if errs == nil {
		t.Fatalf("expected error for empty rules")
	}
}
