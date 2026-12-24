// Package views holds the read DTOs the use cases return. No domain type leaves the application layer: a view is
// plain values, and what the domain keeps in a finer unit (a lift height in decimetres) is translated by the
// adapter that exposes it.
package views

import "time"

// Page is one page of a listing. NextCursor is empty on the last page.
type Page[T any] struct {
	Items      []T
	NextCursor string
}

// LimitsView are the limits of a type; a zero field is absent.
type LimitsView struct {
	MaxLoadKg       int
	MaxLiftHeightDm int
	Positions       int
}

// TypeView is an equipment type.
type TypeView struct {
	Code                     string
	Name                     string
	Class                    string
	Capabilities             []string
	Limits                   LimitsView
	LicenceQualification     string
	RequiresPreUseCheck      bool
	ChecklistTemplateID      string
	ChecklistTemplateVersion int
	Version                  int64
}

// OutOfServiceView is why and since when a unit is out of service.
type OutOfServiceView struct {
	Reason string
	Since  time.Time
}

// UnitView is an equipment unit. LastPassAt is nil when the unit holds no pass; InspectionValidUntil is the pass plus
// the site's validity window at the time of reading, nil when there is no pass.
type UnitView struct {
	ID                   string
	Site                 string
	Code                 string
	TypeCode             string
	Status               string
	OutOfService         *OutOfServiceView
	LastPassAt           *time.Time
	InspectionValidUntil *time.Time
	Version              int64
}

// ItemView is one item of a checklist.
type ItemView struct {
	Code               string
	Text               string
	Required           bool
	AllowNotApplicable bool
}

// TemplateView is one version of a checklist.
type TemplateView struct {
	ID          string
	Version     int
	Title       string
	Items       []ItemView
	PublishedAt time.Time
}

// TemplateSummaryView is a checklist in a list: its latest published version without the items.
type TemplateSummaryView struct {
	ID            string
	LatestVersion int
	Title         string
	ItemCount     int
	PublishedAt   time.Time
}

// PublishedView is the outcome of publishing a template version: Created is true for a new version and false for a
// repeat of the same content.
type PublishedView struct {
	Template TemplateView
	Created  bool
}

// InspectionView is a stored pre-use inspection: codes only.
type InspectionView struct {
	ID                string
	UnitID            string
	Site              string
	TemplateID        string
	TemplateVersion   int
	AssociateID       string
	Answers           map[string]string
	Result            string
	FailedItemCodes   []string
	AdvisoryItemCodes []string
	RecordedAt        time.Time
}

// RecordedView is the outcome of submitting an inspection: the record and what it did to the unit. ValidUntil is
// set on a PASS only.
type RecordedView struct {
	Inspection  InspectionView
	UnitCode    string
	UnitStatus  string
	UnitVersion int64
	ValidUntil  *time.Time
}

// SessionView is a session. EndedAt and EndedReason are empty while it is ACTIVE; StationID is empty when the
// sign-on named none; Limits holds a zero field for each limit the type did not set.
type SessionView struct {
	ID           string
	UnitID       string
	Site         string
	UnitCode     string
	TypeCode     string
	AssociateID  string
	StationID    string
	Capabilities []string
	Limits       LimitsView
	Status       string
	StartedAt    time.Time
	EndedAt      *time.Time
	EndedReason  string
	Version      int64
}

// SignedOnView is the outcome of a sign-on: Created is true for a new session and false when the associate was
// signed on to the unit already, which is the same answer under any key.
type SignedOnView struct {
	Session SessionView
	Created bool
}

// PolicyView is the policy of a site. Version 0 is the default of a site that never stored one.
type PolicyView struct {
	Site                    string
	LicenceCheck            bool
	PreUseGate              bool
	InspectionValidityHours int
	SessionMaxHours         int
	Version                 int64
}

// LicenceAppliedView is the outcome of applying a grant or a revoke: what it did to the copy (APPLIED,
// STALE_IGNORED or TOMBSTONED) and the id of the session it ended, empty when it ended none.
type LicenceAppliedView struct {
	Outcome        string
	EndedSessionID string
}

// SweepView is what one pass of the session sweep did: how many sessions it ended and how many candidates it could
// not end because of an error.
type SweepView struct {
	Ended  int
	Failed int
}
