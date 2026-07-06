package api

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/google/uuid"

	"github.com/ceedeh/bayse-alerter/db/models"
	"github.com/ceedeh/bayse-alerter/engine/bayseclient"
	"github.com/ceedeh/bayse-alerter/engine/validator"
)

type fakeResolver struct {
	event bayseclient.Event
	err   error
}

func (f fakeResolver) ResolveEvent(context.Context, string) (bayseclient.Event, error) {
	return f.event, f.err
}

type fakeStore struct {
	ids []uuid.UUID
	err error
}

func (f fakeStore) CreateRules(context.Context, string, []models.Rule) ([]uuid.UUID, error) {
	return f.ids, f.err
}

type okPinger struct{}

func (okPinger) Ping(context.Context) error { return nil }

func newTestServer(resolver EventResolver, store RuleStore) http.Handler {
	s := NewServer(store, resolver, validator.New(), okPinger{}, nil)
	return s.Router()
}

func sampleEvent() bayseclient.Event {
	return bayseclient.Event{
		Slug: "evt",
		Markets: []bayseclient.Market{
			{ID: "m1", Outcome1Label: "YES", Outcome1Price: 0.5, Outcome2Label: "NO", Outcome2Price: 0.5},
		},
	}
}

func post(t *testing.T, h http.Handler, body any) *httptest.ResponseRecorder {
	t.Helper()
	b, _ := json.Marshal(body)
	req := httptest.NewRequest(http.MethodPost, "/rules", bytes.NewReader(b))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func TestCreateRules_Success(t *testing.T) {
	h := newTestServer(fakeResolver{event: sampleEvent()}, fakeStore{ids: []uuid.UUID{uuid.New(), uuid.New()}})
	rec := post(t, h, createRulesRequest{
		EventSlug: "evt",
		Rules: []validator.RuleInput{
			{MarketID: "m1", Outcome: "YES", Type: "threshold", Direction: "above", Target: 60},
		},
	})
	if rec.Code != http.StatusCreated {
		t.Fatalf("expected 201, got %d (%s)", rec.Code, rec.Body.String())
	}
	var resp struct {
		Success bool `json:"success"`
		Data    struct {
			CreatedRuleIds []uuid.UUID `json:"createdRuleIds"`
		} `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if !resp.Success {
		t.Fatalf("expected success=true")
	}
	if len(resp.Data.CreatedRuleIds) != 2 {
		t.Fatalf("expected 2 ids, got %v", resp.Data.CreatedRuleIds)
	}
}

func TestCreateRules_UnknownSlug(t *testing.T) {
	h := newTestServer(fakeResolver{err: bayseclient.ErrEventNotFound}, fakeStore{})
	rec := post(t, h, createRulesRequest{
		EventSlug: "nope",
		Rules:     []validator.RuleInput{{MarketID: "m1", Outcome: "YES", Type: "threshold", Direction: "above", Target: 60}},
	})
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for unknown slug, got %d", rec.Code)
	}
}

func TestCreateRules_MalformedRule(t *testing.T) {
	h := newTestServer(fakeResolver{event: sampleEvent()}, fakeStore{})
	rec := post(t, h, createRulesRequest{
		EventSlug: "evt",
		Rules:     []validator.RuleInput{{MarketID: "m1", Outcome: "YES", Type: "threshold", Direction: "sideways", Target: 60}},
	})
	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("expected 422 for malformed rule, got %d", rec.Code)
	}
}

func TestCreateRules_Duplicate(t *testing.T) {
	h := newTestServer(fakeResolver{event: sampleEvent()}, fakeStore{err: models.ErrDuplicateRule})
	rec := post(t, h, createRulesRequest{
		EventSlug: "evt",
		Rules:     []validator.RuleInput{{MarketID: "m1", Outcome: "YES", Type: "threshold", Direction: "above", Target: 60}},
	})
	if rec.Code != http.StatusConflict {
		t.Fatalf("expected 409 for duplicate, got %d", rec.Code)
	}
}

func TestCreateRules_MissingSlug(t *testing.T) {
	h := newTestServer(fakeResolver{event: sampleEvent()}, fakeStore{})
	rec := post(t, h, createRulesRequest{Rules: []validator.RuleInput{{MarketID: "m1"}}})
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for missing slug, got %d", rec.Code)
	}
}
