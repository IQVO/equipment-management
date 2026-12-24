package http

import (
	"net/http"
	"net/url"

	"github.com/claudioed/equipment-management/internal/application/usecases"
)

func inspectionLocation(id string) string { return inspectionsPath + "/" + url.PathEscape(id) }

// handleSubmitInspection is POST /sites/{site}/equipment-units/{code}/inspections (SubmitInspection): 201 with the
// record and what it did to the unit. A FAIL is a successful record.
func (s *Server) handleSubmitInspection(w http.ResponseWriter, r *http.Request) {
	site, code, ok := unitTarget(w, r)
	if !ok {
		return
	}
	var req submitInspectionRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, r, err)
		return
	}
	in, err := req.input(site, code)
	if err != nil {
		writeError(w, r, err)
		return
	}
	v, err := s.Service.SubmitInspection(r.Context(), in)
	if err != nil {
		writeError(w, r, err)
		return
	}
	created(w, inspectionLocation(v.Inspection.ID), recordedBody{
		inspectionBody: toInspectionBody(v.Inspection), UnitCode: v.UnitCode, UnitStatus: v.UnitStatus, UnitVersion: v.UnitVersion, ValidUntil: v.ValidUntil,
	})
}

// handleGetInspection is GET /equipment-inspections/{id} (GetInspection). An id that is not an inspection id names
// nothing and is a 404, as the use case says.
func (s *Server) handleGetInspection(w http.ResponseWriter, r *http.Request) {
	id, err := pathParam(r, "id")
	if err != nil {
		writeError(w, r, err)
		return
	}
	v, err := s.Service.GetInspection(r.Context(), id)
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, toInspectionBody(v))
}

// handleListInspections is GET /sites/{site}/equipment-units/{code}/inspections (ListInspections): newest first.
func (s *Server) handleListInspections(w http.ResponseWriter, r *http.Request) {
	site, code, ok := unitTarget(w, r)
	if !ok {
		return
	}
	cursor, limit, err := pageQuery(r)
	if err != nil {
		writeError(w, r, err)
		return
	}
	page, err := s.Service.ListInspections(r.Context(), usecases.ListInspectionsQuery{Site: site, UnitCode: code, Limit: limit, Cursor: cursor})
	if err != nil {
		writeError(w, r, err)
		return
	}
	out := inspectionListBody{Items: make([]inspectionBody, 0, len(page.Items)), NextCursor: page.NextCursor}
	for _, v := range page.Items {
		out.Items = append(out.Items, toInspectionBody(v))
	}
	writeJSON(w, http.StatusOK, out)
}
