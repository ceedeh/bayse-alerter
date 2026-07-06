package models

import (
	"errors"
	"time"

	"github.com/google/uuid"
)

var ErrDuplicateRule = errors.New("duplicate rule")

type RuleType string

const (
	RuleThreshold   RuleType = "threshold"
	RulePercentMove RuleType = "percent_move"
)

type Direction string

const (
	DirectionAbove  Direction = "above"
	DirectionBelow  Direction = "below"
	DirectionUp     Direction = "up"
	DirectionDown   Direction = "down"
	DirectionEither Direction = "either"
)

type RuleState string

const (
	StateArmed     RuleState = "armed"
	StateTriggered RuleState = "triggered"
)

type (
	Rule struct {
		ID            uuid.UUID
		EventSlug     string
		MarketID      string
		Outcome       string
		Type          RuleType
		Direction     Direction
		TargetPrice   float64
		Percent       float64
		WindowSeconds int
		Enabled       bool
		State         RuleState
		CreatedAt     time.Time
		UpdatedAt     time.Time
	}

	Observation struct {
		MarketID   string
		Outcome    string
		Price      float64
		ObservedAt time.Time
	}

	Alert struct {
		ID            uuid.UUID
		RuleID        uuid.UUID
		EventSlug     string
		MarketID      string
		Outcome       string
		ObservedPrice float64
		TriggerValue  float64
		TriggeredAt   time.Time
	}
)
