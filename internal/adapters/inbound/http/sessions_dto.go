package http

import (
	"time"

	"github.com/claudioed/equipment-management/internal/application/views"
)

// signOnRequest is the body of POST .../sessions: who signs on (an opaque id) and, optionally, the station they work at.
type signOnRequest struct {
	AssociateID string  `json:"associate_id"`
	StationID   *string `json:"station_id"` // nil when left out; a named but empty station is refused, never read as absent
}

// signOffRequest is the body of POST /equipment-sessions/{id}/sign-offs, which may be left out: OPERATOR is the default.
type signOffRequest struct {
	ReasonCode string `json:"reason_code"`
}

// sessionBody is a session. ended_at and ended_reason are present once it has ended; station_id when the sign-on named
// one; limits is the snapshot of the type's limits at sign-on, absent when the type sets none.
type sessionBody struct {
	SessionID    string      `json:"session_id"`
	UnitID       string      `json:"unit_id"`
	Site         string      `json:"site"`
	UnitCode     string      `json:"unit_code"`
	TypeCode     string      `json:"type_code"`
	AssociateID  string      `json:"associate_id"`
	StationID    string      `json:"station_id,omitempty"`
	Capabilities []string    `json:"capabilities"`
	Limits       *limitsBody `json:"limits,omitempty"`
	Status       string      `json:"status"`
	StartedAt    time.Time   `json:"started_at"`
	EndedAt      *time.Time  `json:"ended_at,omitempty"`
	EndedReason  string      `json:"ended_reason,omitempty"`
	Version      int64       `json:"version"`
}

func toSessionBody(v views.SessionView) sessionBody {
	return sessionBody{
		SessionID: v.ID, UnitID: v.UnitID, Site: v.Site, UnitCode: v.UnitCode, TypeCode: v.TypeCode, AssociateID: v.AssociateID, StationID: v.StationID,
		Capabilities: nonNil(v.Capabilities), Limits: limitsOf(v.Limits), Status: v.Status, StartedAt: v.StartedAt, EndedAt: v.EndedAt,
		EndedReason: v.EndedReason, Version: v.Version,
	}
}

// sessionListBody is a page of sessions, newest first.
type sessionListBody struct {
	Items      []sessionBody `json:"items"`
	NextCursor string        `json:"nextCursor,omitempty"`
}
