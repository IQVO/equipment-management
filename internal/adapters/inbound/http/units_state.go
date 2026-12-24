package http

import (
	"context"
	"io"
	"net/http"

	"github.com/claudioed/equipment-management/internal/application/views"
)

// noBody refuses a request that carries a body to a command that takes none: the command is named by the path alone,
// and anything else in the body would be silently dropped.
func noBody(r *http.Request) error {
	if r.Body == nil || r.Body == http.NoBody {
		return nil
	}
	rest, err := io.ReadAll(io.LimitReader(r.Body, 1))
	if err != nil || len(rest) > 0 {
		return malformed("this command takes no request body")
	}
	return nil
}

// unitCommand serves a command on one unit that takes no body: it reads the unit's key, refuses a body and answers the
// unit the use case returns.
func unitCommand(run func(ctx context.Context, site, code string) (views.UnitView, error)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		site, code, ok := unitTarget(w, r)
		if !ok {
			return
		}
		if err := noBody(r); err != nil {
			writeError(w, r, err)
			return
		}
		v, err := run(r.Context(), site, code)
		if err != nil {
			writeError(w, r, err)
			return
		}
		writeJSON(w, http.StatusOK, toUnitBody(v))
	}
}

// handleTakeOutOfService is POST .../out-of-service-periods (TakeUnitOutOfService): a unit in use leaves it through its
// session, which the use case ends in the same unit of work.
func (s *Server) handleTakeOutOfService(w http.ResponseWriter, r *http.Request) {
	site, code, ok := unitTarget(w, r)
	if !ok {
		return
	}
	var req takeOutOfServiceRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, r, err)
		return
	}
	v, err := s.Service.TakeUnitOutOfService(r.Context(), site, code, req.Reason)
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, toUnitBody(v))
}

// handleReturnToService is POST .../returns-to-service (ReturnUnitToService).
func (s *Server) handleReturnToService(w http.ResponseWriter, r *http.Request) {
	unitCommand(s.Service.ReturnUnitToService)(w, r)
}

// handleReportDefect is POST .../defect-reports (ReportDefect): the reason is fixed, DEFECT_REPORTED, and the session of
// a unit in use ends with it.
func (s *Server) handleReportDefect(w http.ResponseWriter, r *http.Request) {
	unitCommand(s.Service.ReportDefect)(w, r)
}

// handleStartCharging is POST .../charging-starts (StartCharging).
func (s *Server) handleStartCharging(w http.ResponseWriter, r *http.Request) {
	unitCommand(s.Service.StartCharging)(w, r)
}

// handleEndCharging is POST .../charging-ends (EndCharging).
func (s *Server) handleEndCharging(w http.ResponseWriter, r *http.Request) {
	unitCommand(s.Service.EndCharging)(w, r)
}
