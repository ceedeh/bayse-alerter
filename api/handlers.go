package api

import (
	"encoding/json"
	"errors"
	"net/http"

	"github.com/google/uuid"

	"github.com/ceedeh/bayse-alerter/db/models"
	"github.com/ceedeh/bayse-alerter/engine/bayseclient"
	"github.com/ceedeh/bayse-alerter/engine/validator"
)

type (
	response struct {
		Success bool   `json:"success"`
		Message string `json:"message"`
		Data    any    `json:"data"`
	}

	createRulesRequest struct {
		EventSlug string                `json:"eventSlug"`
		Rules     []validator.RuleInput `json:"rules"`
	}

	createRulesData struct {
		EventSlug      string      `json:"eventSlug"`
		CreatedRuleIds []uuid.UUID `json:"createdRuleIds"`
	}

	validationData struct {
		Fields []validator.FieldError `json:"fields"`
	}
)

func writeJSON(w http.ResponseWriter, status int, success bool, message string, data any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(response{Success: success, Message: message, Data: data})
}

func (s *Server) handleHealth(w http.ResponseWriter, r *http.Request) {
	if err := s.health.Ping(r.Context()); err != nil {
		writeJSON(w, http.StatusServiceUnavailable, false, "database unavailable", nil)
		return
	}
	writeJSON(w, http.StatusOK, true, "ok", nil)
}

func (s *Server) handleCreateRules(w http.ResponseWriter, r *http.Request) {
	var req createRulesRequest
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	if err := dec.Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, false, "invalid JSON body", nil)
		return
	}
	if req.EventSlug == "" {
		writeJSON(w, http.StatusBadRequest, false, "eventSlug is required", nil)
		return
	}

	event, err := s.resolver.ResolveEvent(r.Context(), req.EventSlug)
	if err != nil {
		if errors.Is(err, bayseclient.ErrEventNotFound) {
			writeJSON(w, http.StatusBadRequest, false, "unknown event slug", nil)
			return
		}
		s.log.Error("resolve event", "slug", req.EventSlug, "err", err)
		writeJSON(w, http.StatusBadGateway, false, "failed to resolve event with Bayse", nil)
		return
	}

	rules, fieldErrs := s.valid.ValidateRules(req.EventSlug, req.Rules, event)
	if len(fieldErrs) > 0 {
		writeJSON(w, http.StatusUnprocessableEntity, false, "invalid rules", validationData{Fields: fieldErrs})
		return
	}

	ids, err := s.store.CreateRules(r.Context(), req.EventSlug, rules)
	if err != nil {
		if errors.Is(err, models.ErrDuplicateRule) {
			writeJSON(w, http.StatusConflict, false, "one or more rules already exist", nil)
			return
		}
		s.log.Error("create rules", "err", err)
		writeJSON(w, http.StatusInternalServerError, false, "failed to persist rules", nil)
		return
	}

	writeJSON(w, http.StatusCreated, true, "rules created", createRulesData{
		EventSlug:      req.EventSlug,
		CreatedRuleIds: ids,
	})
}
