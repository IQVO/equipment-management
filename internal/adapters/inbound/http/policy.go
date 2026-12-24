package http

import (
	"net/http"

	"github.com/claudioed/equipment-management/internal/application/usecases"
	"github.com/claudioed/equipment-management/internal/application/views"
)

// policyRequest is the body of PUT /sites/{site}/equipment-policy: the whole policy again and the version the caller
// read (0 for a site that stored none). Every member is required, so a switch left out is never read as off.
type policyRequest struct {
	LicenceCheck            *bool  `json:"licence_check"`
	PreUseGate              *bool  `json:"pre_use_gate"`
	InspectionValidityHours *whole `json:"inspection_validity_hours"`
	SessionMaxHours         *whole `json:"session_max_hours"`
	Version                 *whole `json:"version"`
}

func (r policyRequest) input(site string) (usecases.ChangePolicyInput, error) {
	for _, m := range []struct {
		name    string
		missing bool
	}{
		{"licence_check", r.LicenceCheck == nil}, {"pre_use_gate", r.PreUseGate == nil}, {"inspection_validity_hours", r.InspectionValidityHours == nil},
		{"session_max_hours", r.SessionMaxHours == nil}, {"version", r.Version == nil},
	} {
		if m.missing {
			return usecases.ChangePolicyInput{}, malformed(m.name + " is required: a policy is replaced as a whole, under the version you read")
		}
	}
	return usecases.ChangePolicyInput{
		Site: site, LicenceCheck: *r.LicenceCheck, PreUseGate: *r.PreUseGate, InspectionValidityHours: int(*r.InspectionValidityHours),
		SessionMaxHours: int(*r.SessionMaxHours), ExpectedVersion: int64(*r.Version),
	}, nil
}

// policyBody is the policy of a site; version 0 is the default of a site that stored none.
type policyBody struct {
	Site                    string `json:"site"`
	LicenceCheck            bool   `json:"licence_check"`
	PreUseGate              bool   `json:"pre_use_gate"`
	InspectionValidityHours int    `json:"inspection_validity_hours"`
	SessionMaxHours         int    `json:"session_max_hours"`
	Version                 int64  `json:"version"`
}

func toPolicyBody(v views.PolicyView) policyBody {
	return policyBody{
		Site: v.Site, LicenceCheck: v.LicenceCheck, PreUseGate: v.PreUseGate, InspectionValidityHours: v.InspectionValidityHours,
		SessionMaxHours: v.SessionMaxHours, Version: v.Version,
	}
}

// handleGetPolicy is GET /sites/{site}/equipment-policy (GetSitePolicy): the stored policy, or the default.
func (s *Server) handleGetPolicy(w http.ResponseWriter, r *http.Request) {
	site, err := pathSite(r)
	if err != nil {
		writeError(w, r, err)
		return
	}
	v, err := s.Service.GetSitePolicy(r.Context(), site)
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, toPolicyBody(v))
}

// handleChangePolicy is PUT /sites/{site}/equipment-policy (ChangeSitePolicy): a full replacement under the version the
// caller read. Settings equal to the stored ones change nothing and keep the version.
func (s *Server) handleChangePolicy(w http.ResponseWriter, r *http.Request) {
	site, err := pathSite(r)
	if err != nil {
		writeError(w, r, err)
		return
	}
	var req policyRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, r, err)
		return
	}
	in, err := req.input(site)
	if err != nil {
		writeError(w, r, err)
		return
	}
	v, err := s.Service.ChangeSitePolicy(r.Context(), in)
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, toPolicyBody(v))
}
