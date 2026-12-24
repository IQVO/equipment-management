package http

import (
	"net/http"
	"net/url"

	"github.com/claudioed/equipment-management/internal/application/usecases"
)

func unitLocation(site, code string) string {
	return "/sites/" + url.PathEscape(site) + "/equipment-units/" + url.PathEscape(code)
}

// unitTarget reads and validates {site} and {code}; ok is false once the problem was written.
func unitTarget(w http.ResponseWriter, r *http.Request) (site, code string, ok bool) {
	site, err := pathSite(r)
	if err != nil {
		writeError(w, r, err)
		return "", "", false
	}
	code, err = pathUnitCode(r)
	if err != nil {
		writeError(w, r, err)
		return "", "", false
	}
	return site, code, true
}

// handleRegisterUnit is POST /sites/{site}/equipment-units (RegisterUnit).
func (s *Server) handleRegisterUnit(w http.ResponseWriter, r *http.Request) {
	site, err := pathSite(r)
	if err != nil {
		writeError(w, r, err)
		return
	}
	var req registerUnitRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, r, err)
		return
	}
	v, err := s.Service.RegisterUnit(r.Context(), site, req.UnitCode, req.TypeCode)
	if err != nil {
		writeError(w, r, err)
		return
	}
	created(w, unitLocation(v.Site, v.Code), toUnitBody(v))
}

// handleGetUnit is GET /sites/{site}/equipment-units/{code} (GetUnit).
func (s *Server) handleGetUnit(w http.ResponseWriter, r *http.Request) {
	site, code, ok := unitTarget(w, r)
	if !ok {
		return
	}
	v, err := s.Service.GetUnit(r.Context(), site, code)
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, toUnitBody(v))
}

// handleListUnits is GET /sites/{site}/equipment-units (ListUnits): a page by unit code, optionally of one type or one
// status.
func (s *Server) handleListUnits(w http.ResponseWriter, r *http.Request) {
	site, err := pathSite(r)
	if err != nil {
		writeError(w, r, err)
		return
	}
	if name := unknownParam(r, "type", "status", "limit", "cursor"); name != "" {
		writeError(w, r, errUnknownQuery(name))
		return
	}
	typeCode, err := queryTypeCode(r, "type")
	if err != nil {
		writeError(w, r, err)
		return
	}
	status, err := filterQuery(r, "status")
	if err != nil {
		writeError(w, r, err)
		return
	}
	cursor, err := singleQuery(r, "cursor")
	if err != nil {
		writeError(w, r, err)
		return
	}
	limit, err := queryLimit(r)
	if err != nil {
		writeError(w, r, err)
		return
	}
	page, err := s.Service.ListUnits(r.Context(), usecases.ListUnitsQuery{Site: site, TypeCode: typeCode, Status: status, Limit: limit, Cursor: cursor})
	if err != nil {
		writeError(w, r, err)
		return
	}
	out := unitListBody{Items: make([]unitBody, 0, len(page.Items)), NextCursor: page.NextCursor}
	for _, v := range page.Items {
		out.Items = append(out.Items, toUnitBody(v))
	}
	writeJSON(w, http.StatusOK, out)
}
