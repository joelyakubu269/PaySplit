package splits

import (
	"errors"
	"net/http"

	"github.com/google/uuid"
	"github.com/joelyakubu269/paysplit/internal/db"
	"github.com/joelyakubu269/paysplit/internal/httpx"
	"github.com/joelyakubu269/paysplit/internal/respond"
)

// CreateRule handles POST /v1/rules (authenticated).
func (s *Service) CreateRuleHandler(w http.ResponseWriter, r *http.Request) {
	var in RuleInput
	if !httpx.Decode(w, r, &in) {
		return
	}
	userID := httpx.UserIDFrom(r.Context())
	rule, err := s.CreateRule(r.Context(), userID, in)
	if err != nil {
		writeRuleError(w, err)
		return
	}
	respond.JSON(w, http.StatusCreated, ruleView(rule))
}

// ListRules handles GET /v1/rules (authenticated).
func (s *Service) ListRulesHandler(w http.ResponseWriter, r *http.Request) {
	userID := httpx.UserIDFrom(r.Context())
	rules, err := s.ListRules(r.Context(), userID)
	if err != nil {
		respond.Error(w, http.StatusInternalServerError, "internal_error", "could not load rules")
		return
	}
	out := make([]map[string]any, 0, len(rules))
	for _, r := range rules {
		out = append(out, ruleView(r))
	}
	respond.JSON(w, http.StatusOK, out)
}

type ruleIDRequest struct {
	ID string `json:"id"`
}

type setActiveRequest struct {
	Active bool `json:"active"`
}

// DeleteRule handles DELETE /v1/rules/{id}.
func (s *Service) DeleteRuleHandler(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		respond.Error(w, http.StatusBadRequest, "invalid_id", "bad rule id")
		return
	}
	userID := httpx.UserIDFrom(r.Context())
	if err := s.DeleteRule(r.Context(), userID, id); err != nil {
		writeRuleError(w, err)
		return
	}
	respond.JSON(w, http.StatusOK, map[string]string{"status": "deleted"})
}

// SetActive handles PATCH /v1/rules/{id}/active.
func (s *Service) SetActiveHandler(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		respond.Error(w, http.StatusBadRequest, "invalid_id", "bad rule id")
		return
	}
	var req setActiveRequest
	if !httpx.Decode(w, r, &req) {
		return
	}
	userID := httpx.UserIDFrom(r.Context())
	if err := s.SetRuleActive(r.Context(), userID, id, req.Active); err != nil {
		writeRuleError(w, err)
		return
	}
	respond.JSON(w, http.StatusOK, map[string]any{"id": id, "active": req.Active})
}

func ruleView(r db.SplitRule) map[string]any {
	return map[string]any{
		"id":                    r.ID,
		"label":                 r.Label,
		"rule_type":             r.RuleType,
		"amount_kobo":           r.AmountKobo.Int64,
		"basis_points":          r.BasisPoints.Int32,
		"priority":              r.Priority,
		"destination_wallet_id": nullableUUID(r.DestinationWalletID),
		"beneficiary_id":        nullableUUID(r.BeneficiaryID),
		"active":                r.Active,
	}
}

func nullableUUID(n uuid.NullUUID) any {
	if !n.Valid {
		return nil
	}
	return n.UUID
}

func writeRuleError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, ErrRuleNotFound), errors.Is(err, ErrNotOwner):
		respond.Error(w, http.StatusNotFound, "not_found", "rule not found")
	case errors.Is(err, ErrDestinationReq):
		respond.Error(w, http.StatusBadRequest, "invalid_destination", err.Error())
	default:
		respond.Error(w, http.StatusBadRequest, "invalid_rule", err.Error())
	}
}
