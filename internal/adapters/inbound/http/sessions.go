package http

import (
	"bytes"
	"io"
	"net/http"
	"net/url"

	"github.com/claudioed/equipment-management/internal/application/usecases"
	"github.com/claudioed/equipment-management/internal/domain/shared"
)

func sessionLocation(id string) string { return sessionsPath + "/" + url.PathEscape(id) }

// handleSignOn is POST /sites/{site}/equipment-units/{code}/sessions (SignOn): 201 with the Location of the new
// session, 200 with the session that exists when the associate is signed on to the unit already, under any key.
func (s *Server) handleSignOn(w http.ResponseWriter, r *http.Request) {
	site, code, ok := unitTarget(w, r)
	if !ok {
		return
	}
	var req signOnRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, r, err)
		return
	}
	station := ""
	if req.StationID != nil {
		if *req.StationID == "" {
			writeError(w, r, shared.ErrInvalidStationID)
			return
		}
		station = *req.StationID
	}
	v, err := s.Service.SignOn(r.Context(), usecases.SignOnInput{Site: site, UnitCode: code, AssociateID: req.AssociateID, StationID: station})
	if err != nil {
		writeError(w, r, err)
		return
	}
	if v.Created {
		created(w, sessionLocation(v.Session.ID), toSessionBody(v.Session))
		return
	}
	writeJSON(w, http.StatusOK, toSessionBody(v.Session))
}

// decodeOptionalJSON is decodeJSON for a body that may be left out: an empty body is the zero value of dest.
func decodeOptionalJSON(r *http.Request, dest any) error {
	if r.Body == nil || r.Body == http.NoBody {
		return nil
	}
	data, err := io.ReadAll(io.LimitReader(r.Body, maxBodyBytes+1))
	if err != nil {
		return malformed("the body could not be read")
	}
	if len(data) == 0 {
		return nil
	}
	r.Body = io.NopCloser(bytes.NewReader(data))
	return decodeJSON(r, dest)
}

// handleSignOff is POST /equipment-sessions/{id}/sign-offs (SignOff): idempotent by state. A session that has ended is
// answered as it is stored, with its first reason, whatever the body says.
func (s *Server) handleSignOff(w http.ResponseWriter, r *http.Request) {
	id, err := pathParam(r, "id")
	if err != nil {
		writeError(w, r, err)
		return
	}
	var req signOffRequest
	if err := decodeOptionalJSON(r, &req); err != nil {
		writeError(w, r, err)
		return
	}
	v, err := s.Service.SignOff(r.Context(), id, req.ReasonCode)
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, toSessionBody(v))
}

// handleGetSession is GET /equipment-sessions/{id} (GetSession), active or ended. An id that is not a session id names
// nothing and is a 404, as the use case says.
func (s *Server) handleGetSession(w http.ResponseWriter, r *http.Request) {
	id, err := pathParam(r, "id")
	if err != nil {
		writeError(w, r, err)
		return
	}
	v, err := s.Service.GetSession(r.Context(), id)
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, toSessionBody(v))
}

// handleListSessions is GET /sites/{site}/equipment-sessions (ListSessions): newest first, optionally of one status, one
// associate or one unit. "What am I signed on to" is the associate with status ACTIVE.
func (s *Server) handleListSessions(w http.ResponseWriter, r *http.Request) {
	site, err := pathSite(r)
	if err != nil {
		writeError(w, r, err)
		return
	}
	q, err := sessionQuery(r, site)
	if err != nil {
		writeError(w, r, err)
		return
	}
	page, err := s.Service.ListSessions(r.Context(), q)
	if err != nil {
		writeError(w, r, err)
		return
	}
	out := sessionListBody{Items: make([]sessionBody, 0, len(page.Items)), NextCursor: page.NextCursor}
	for _, v := range page.Items {
		out.Items = append(out.Items, toSessionBody(v))
	}
	writeJSON(w, http.StatusOK, out)
}

// sessionQuery reads the filters of the session list; an associate or a unit code that is no such thing is a refusal of
// the filter, not a list that happens to be empty.
func sessionQuery(r *http.Request, site string) (usecases.ListSessionsQuery, error) {
	q := usecases.ListSessionsQuery{Site: site}
	var err error
	if q.Status, err = filterQuery(r, "status"); err != nil {
		return q, err
	}
	if q.AssociateID, err = queryAssociateID(r, "associate_id"); err != nil {
		return q, err
	}
	if q.UnitCode, err = queryUnitCode(r, "unit_code"); err != nil {
		return q, err
	}
	q.Cursor, q.Limit, err = pageQuery(r, "status", "associate_id", "unit_code")
	return q, err
}

// queryAssociateID reads an optional associate id filter: the canonical spelling of a valid id.
func queryAssociateID(r *http.Request, name string) (string, error) {
	raw, err := filterQuery(r, name)
	if err != nil || raw == "" {
		return "", err
	}
	if a, perr := shared.NewAssociateID(raw); perr != nil || a.String() != raw {
		return "", invalidQuery(name, "must be an associate id")
	}
	return raw, nil
}

// queryUnitCode reads an optional unit code filter.
func queryUnitCode(r *http.Request, name string) (string, error) {
	raw, err := filterQuery(r, name)
	if err != nil || raw == "" {
		return "", err
	}
	if _, perr := shared.NewUnitCode(raw); perr != nil {
		return "", invalidQuery(name, "must be a unit code")
	}
	return raw, nil
}
