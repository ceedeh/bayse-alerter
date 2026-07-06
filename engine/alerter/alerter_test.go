package alerter

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"

	"github.com/ceedeh/bayse-alerter/db/models"
)

var ruleID = uuid.New()

type fakeStore struct {
	triggered map[uuid.UUID]bool
	inserts   int
	err       error
}

func newFakeStore() *fakeStore { return &fakeStore{triggered: map[uuid.UUID]bool{}} }

func (f *fakeStore) FireAlert(_ context.Context, rule models.Rule, _, _ float64) (bool, error) {
	if f.err != nil {
		return false, f.err
	}
	if f.triggered[rule.ID] {
		return false, nil
	}
	f.triggered[rule.ID] = true
	f.inserts++
	return true, nil
}

func TestFire_WritesOnce(t *testing.T) {
	store := newFakeStore()
	a := New(store)
	rule := models.Rule{ID: ruleID, State: models.StateArmed}

	fired, err := a.Fire(context.Background(), rule, 61, 61)
	if err != nil || !fired {
		t.Fatalf("first fire: fired=%v err=%v", fired, err)
	}
	if store.inserts != 1 {
		t.Fatalf("expected 1 insert, got %d", store.inserts)
	}
}

func TestFire_IdempotentWhileTriggered(t *testing.T) {
	store := newFakeStore()
	a := New(store)
	rule := models.Rule{ID: ruleID, State: models.StateArmed}

	_, _ = a.Fire(context.Background(), rule, 61, 61)
	fired, err := a.Fire(context.Background(), rule, 62, 62)
	if err != nil {
		t.Fatalf("unexpected err: %v", err)
	}
	if fired {
		t.Fatalf("second fire should be a no-op")
	}
	if store.inserts != 1 {
		t.Fatalf("expected exactly 1 insert after duplicate, got %d", store.inserts)
	}
}

func TestFire_PropagatesError(t *testing.T) {
	store := newFakeStore()
	store.err = errors.New("db down")
	a := New(store)

	_, err := a.Fire(context.Background(), models.Rule{ID: ruleID}, 61, 61)
	if err == nil {
		t.Fatalf("expected error to propagate")
	}
}
