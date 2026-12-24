package http

import (
	"net/http"
	"net/url"

	"github.com/claudioed/equipment-management/internal/application/usecases"
)

func typeLocation(code string) string { return typesPath + "/" + url.PathEscape(code) }

// handleDefineType is POST /equipment-types (DefineType).
func (s *Server) handleDefineType(w http.ResponseWriter, r *http.Request) {
	var req defineTypeRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, r, err)
		return
	}
	in, err := req.input(req.Code)
	if err != nil {
		writeError(w, r, err)
		return
	}
	v, err := s.Service.DefineType(r.Context(), in)
	if err != nil {
		writeError(w, r, err)
		return
	}
	created(w, typeLocation(v.Code), toTypeBody(v))
}

// handleRedefineType is PUT /equipment-types/{code} (RedefineType): a full replace of every definable field, guarded by
// the version the caller read.
func (s *Server) handleRedefineType(w http.ResponseWriter, r *http.Request) {
	code, err := pathTypeCode(r)
	if err != nil {
		writeError(w, r, err)
		return
	}
	var req redefineTypeRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, r, err)
		return
	}
	if req.Version == nil {
		writeError(w, r, malformed("version is required: the version of the type you read"))
		return
	}
	in, err := req.input(code)
	if err != nil {
		writeError(w, r, err)
		return
	}
	v, err := s.Service.RedefineType(r.Context(), in, int64(*req.Version))
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, toTypeBody(v))
}

// handleGetType is GET /equipment-types/{code} (GetType).
func (s *Server) handleGetType(w http.ResponseWriter, r *http.Request) {
	code, err := pathTypeCode(r)
	if err != nil {
		writeError(w, r, err)
		return
	}
	v, err := s.Service.GetType(r.Context(), code)
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, toTypeBody(v))
}

// handleListTypes is GET /equipment-types (ListTypes): a page by code, optionally of one class.
func (s *Server) handleListTypes(w http.ResponseWriter, r *http.Request) {
	if name := unknownParam(r, "class", "limit", "cursor"); name != "" {
		writeError(w, r, errUnknownQuery(name))
		return
	}
	class, err := filterQuery(r, "class")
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
	page, err := s.Service.ListTypes(r.Context(), usecases.ListTypesQuery{Class: class, Limit: limit, Cursor: cursor})
	if err != nil {
		writeError(w, r, err)
		return
	}
	out := typeListBody{Items: make([]typeBody, 0, len(page.Items)), NextCursor: page.NextCursor}
	for _, v := range page.Items {
		out.Items = append(out.Items, toTypeBody(v))
	}
	writeJSON(w, http.StatusOK, out)
}
