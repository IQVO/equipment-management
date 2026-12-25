package http

import (
	"encoding/json"
	"time"

	"github.com/claudioed/equipment-management/internal/application/views"
)

// signOnRequest is the body of POST .../sessions: who signs on (an opaque id) and, optionally, the station they work at.
type signOnRequest struct {
	AssociateID string      `json:"associate_id"`
	StationID   namedString `json:"station_id"` // Named is false when left out; named but empty or null is refused, never read as absent
}

// namedString is an optional string member that tells "left out" from "named": a JSON null counts as named and empty,
// so the schema's "string, 1 to 64 bytes" is enforced and null is not a second way to say "no station".
type namedString struct {
	Named bool
	Value string
}

// UnmarshalJSON is called for a member that is present, null included (encoding/json skips it for a member left out).
func (n *namedString) UnmarshalJSON(b []byte) error {
	n.Named = true
	if string(b) == "null" {
		n.Value = ""
		return nil
	}
	return json.Unmarshal(b, &n.Value)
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
