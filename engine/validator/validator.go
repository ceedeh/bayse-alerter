package validator

import (
	"fmt"
	"time"

	"github.com/ceedeh/bayse-alerter/db/models"
	"github.com/ceedeh/bayse-alerter/engine/bayseclient"
)

type (
	MarketState struct {
		Price   float64
		History []models.Observation
		Now     time.Time
	}

	EvalResult struct {
		ShouldFire   bool
		TriggerValue float64
		NewState     models.RuleState
	}

	Validator struct{}
)

func New() *Validator {
	return &Validator{}
}

func (v *Validator) Evaluate(rule models.Rule, st MarketState) EvalResult {
	met, triggerValue := v.conditionMet(rule, st)

	switch {
	case met && rule.State == models.StateArmed:
		return EvalResult{ShouldFire: true, TriggerValue: triggerValue, NewState: models.StateTriggered}
	case met:
		return EvalResult{ShouldFire: false, TriggerValue: triggerValue, NewState: models.StateTriggered}
	default:
		return EvalResult{ShouldFire: false, TriggerValue: triggerValue, NewState: models.StateArmed}
	}
}

func (v *Validator) conditionMet(rule models.Rule, st MarketState) (bool, float64) {
	switch rule.Type {
	case models.RuleThreshold:
		switch rule.Direction {
		case models.DirectionAbove:
			return st.Price > rule.TargetPrice, st.Price
		case models.DirectionBelow:
			return st.Price < rule.TargetPrice, st.Price
		}
		return false, st.Price

	case models.RulePercentMove:
		ref, ok := referencePrice(st, rule.WindowSeconds)
		if !ok || ref == 0 {
			return false, 0
		}
		pct := (st.Price - ref) / ref * 100
		switch rule.Direction {
		case models.DirectionUp:
			return pct >= rule.Percent, pct
		case models.DirectionDown:
			return pct <= -rule.Percent, pct
		default:
			return abs(pct) >= rule.Percent, pct
		}
	}
	return false, st.Price
}

// referencePrice returns the oldest observation within the window (History is
// newest-first), the baseline a percent-move is measured against.
func referencePrice(st MarketState, windowSeconds int) (float64, bool) {
	if len(st.History) == 0 {
		return 0, false
	}
	cutoff := st.Now.Add(-time.Duration(windowSeconds) * time.Second)

	ref := 0.0
	found := false
	for _, o := range st.History {
		if !o.ObservedAt.Before(cutoff) {
			ref = o.Price
			found = true
		}
	}
	return ref, found
}

func abs(f float64) float64 {
	if f < 0 {
		return -f
	}
	return f
}

type RuleInput struct {
	MarketID      string  `json:"marketId"`
	Outcome       string  `json:"outcome"`
	Type          string  `json:"type"`
	Direction     string  `json:"direction"`
	Target        float64 `json:"target"`
	Percent       float64 `json:"percent"`
	WindowSeconds int     `json:"windowSeconds"`
}

type FieldError struct {
	Index   int    `json:"index"`
	Field   string `json:"field"`
	Message string `json:"message"`
}

func (e FieldError) Error() string {
	return fmt.Sprintf("rules[%d].%s: %s", e.Index, e.Field, e.Message)
}

func (v *Validator) ValidateRules(eventSlug string, inputs []RuleInput, event bayseclient.Event) ([]models.Rule, []FieldError) {
	if len(inputs) == 0 {
		return nil, []FieldError{{Index: -1, Field: "rules", Message: "at least one rule is required"}}
	}

	var errs []FieldError
	out := make([]models.Rule, 0, len(inputs))

	for i, in := range inputs {
		if in.MarketID == "" {
			errs = append(errs, FieldError{i, "marketId", "is required"})
		}
		if in.Outcome == "" {
			errs = append(errs, FieldError{i, "outcome", "is required"})
		}
		outcome := in.Outcome
		if in.MarketID != "" && in.Outcome != "" {
			if label, ok := event.FindOutcome(in.MarketID, in.Outcome); ok {
				outcome = label
			} else {
				errs = append(errs, FieldError{i, "marketId", "unknown market/outcome for this event"})
			}
		}

		rule := models.Rule{
			EventSlug: eventSlug,
			MarketID:  in.MarketID,
			Outcome:   outcome,
			Type:      models.RuleType(in.Type),
			State:     models.StateArmed,
			Enabled:   true,
		}

		switch models.RuleType(in.Type) {
		case models.RuleThreshold:
			switch models.Direction(in.Direction) {
			case models.DirectionAbove, models.DirectionBelow:
				rule.Direction = models.Direction(in.Direction)
			default:
				errs = append(errs, FieldError{i, "direction", "must be 'above' or 'below' for threshold rules"})
			}
			if in.Target < 0 || in.Target > 100 {
				errs = append(errs, FieldError{i, "target", "must be between 0 and 100 (cents)"})
			}
			rule.TargetPrice = in.Target

		case models.RulePercentMove:
			switch models.Direction(in.Direction) {
			case models.DirectionUp, models.DirectionDown, models.DirectionEither:
				rule.Direction = models.Direction(in.Direction)
			default:
				errs = append(errs, FieldError{i, "direction", "must be 'up', 'down', or 'either' for percent_move rules"})
			}
			if in.Percent <= 0 {
				errs = append(errs, FieldError{i, "percent", "must be greater than 0"})
			}
			if in.WindowSeconds <= 0 {
				errs = append(errs, FieldError{i, "windowSeconds", "must be greater than 0"})
			}
			rule.Percent = in.Percent
			rule.WindowSeconds = in.WindowSeconds

		default:
			errs = append(errs, FieldError{i, "type", "must be 'threshold' or 'percent_move'"})
		}

		out = append(out, rule)
	}

	if len(errs) > 0 {
		return nil, errs
	}
	return out, nil
}
