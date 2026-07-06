package api

import (
	"context"
	"log/slog"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"
	"github.com/google/uuid"

	"github.com/ceedeh/bayse-alerter/db/models"
	"github.com/ceedeh/bayse-alerter/engine/bayseclient"
	"github.com/ceedeh/bayse-alerter/engine/validator"
)

type (
	RuleStore interface {
		CreateRules(ctx context.Context, eventSlug string, rules []models.Rule) ([]uuid.UUID, error)
	}

	EventResolver interface {
		ResolveEvent(ctx context.Context, slug string) (bayseclient.Event, error)
	}

	RuleValidator interface {
		ValidateRules(eventSlug string, inputs []validator.RuleInput, event bayseclient.Event) ([]models.Rule, []validator.FieldError)
	}

	Pinger interface {
		Ping(ctx context.Context) error
	}

	Server struct {
		store    RuleStore
		resolver EventResolver
		valid    RuleValidator
		health   Pinger
		log      *slog.Logger
	}
)

func NewServer(store RuleStore, resolver EventResolver, valid RuleValidator, health Pinger, log *slog.Logger) *Server {
	if log == nil {
		log = slog.Default()
	}
	return &Server{store: store, resolver: resolver, valid: valid, health: health, log: log}
}

func (s *Server) Router() http.Handler {
	r := chi.NewRouter()
	r.Use(middleware.RequestID)
	r.Use(middleware.Recoverer)
	r.Use(middleware.Timeout(30 * time.Second))
	r.Use(middleware.AllowContentType("application/json"))

	r.Get("/health", s.handleHealth)
	r.Post("/rules", s.handleCreateRules)
	return r
}
