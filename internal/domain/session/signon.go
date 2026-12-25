package session

import (
	"time"

	"github.com/claudioed/equipment-management/internal/domain/equipment"
	"github.com/claudioed/equipment-management/internal/domain/inspection"
	"github.com/claudioed/equipment-management/internal/domain/licence"
	"github.com/claudioed/equipment-management/internal/domain/policy"
	"github.com/claudioed/equipment-management/internal/domain/shared"
)

// SignOnFacts is everything a sign-on decision needs, read by the caller under the locks the design names. The
// decision is a pure function of them and of the time.
type SignOnFacts struct {
	// Unit is the unit signed on to; nil when there is no such unit.
	Unit *equipment.Unit
	// Type is the unit's type.
	Type *equipment.Type
	// Policy is the policy of the unit's site: the default policy when the site has none.
	Policy *policy.Policy
	// Associate is who signs on. The station occupant's id is this id.
	Associate shared.AssociateID
	// Station is the station signed on at; empty for none.
	Station shared.StationID
	// OnUnit is the ACTIVE session on the unit, nil for none.
	OnUnit *Session
	// OfAssociate is the associate's ACTIVE session on any unit, nil for none.
	OfAssociate *Session
	// Licence is the copy of the associate's licence for the type's qualification; nil for no row. It is read
	// only when the policy checks licences and the type names one.
	Licence *licence.Standing
}

// Decision is what a sign-on that is not refused comes to.
type Decision struct {
	// Existing is the associate's session on the unit when they are signed on to it already: the sign-on is then
	// answered with that session and changes nothing, under any key.
	Existing *Session
	// LicenceChecked is true when the policy was on, the type names a licence and it was valid.
	LicenceChecked bool
	// InspectionChecked is true when the gate was on, the type requires a check and the unit's pass was fresh.
	InspectionChecked bool
}

// AlreadySignedOn reports whether the associate is signed on to the unit already.
func (d Decision) AlreadySignedOn() bool { return d.Existing != nil }

// Decide decides a sign-on. The first refusal that holds wins, in this order:
//
//	unit unknown; unit out of service; unit in use by another associate (by this one it is no refusal: the existing
//	session is the answer); unit charging; unit awaiting its first pass with the gate on; the associate signed on to
//	another unit; the licence (missing, expired, not yet valid) when the policy checks it and the type names one;
//	no fresh pass when the gate is on and the type requires a check.
//
// A malformed associate or station is refused before any of them. Facts that contradict each other are
// ErrInconsistentFacts, not a refusal.
func Decide(now time.Time, f SignOnFacts) (Decision, error) {
	if err := f.validate(); err != nil {
		return Decision{}, err
	}
	if existing, err := f.checkUnit(); err != nil || existing != nil {
		return Decision{Existing: existing}, err
	}
	if err := f.checkAssociate(); err != nil {
		return Decision{}, err
	}
	licenceChecked, err := f.checkLicence(now)
	if err != nil {
		return Decision{}, err
	}
	inspectionChecked, err := f.checkInspection(now)
	if err != nil {
		return Decision{}, err
	}
	return Decision{LicenceChecked: licenceChecked, InspectionChecked: inspectionChecked}, nil
}

// SignOn decides the sign-on and, when it is not refused and not already a session, starts the session at version 1
// and puts the unit in use: it raises SignedOn on the session and AvailabilityChanged on the unit, and the caller
// publishes them in that order. When the associate is signed on to the unit already it returns that session and
// raises nothing. A refusal changes nothing.
func SignOn(now time.Time, id shared.SessionID, f SignOnFacts) (*Session, Decision, error) {
	if !id.Valid() {
		return nil, Decision{}, shared.ErrInvalidSessionID
	}
	d, err := Decide(now, f)
	if err != nil {
		return nil, Decision{}, err
	}
	if d.AlreadySignedOn() {
		return d.Existing, d, nil
	}
	if err := f.Unit.SignOn(now, f.Policy.PreUseGate()); err != nil {
		return nil, Decision{}, err
	}
	s := &Session{
		id: id, unitID: f.Unit.ID(), site: f.Unit.Site(), unitCode: f.Unit.Code(), typeCode: f.Type.Code(), associate: f.Associate, station: f.Station,
		capabilities: f.Type.Capabilities(), limits: Limits{Positions: f.Type.Limits().Positions, MaxLoadKg: f.Type.Limits().MaxLoadKg},
		status: StatusActive, startedAt: now, version: 1,
	}
	s.events = append(s.events, SignedOn{
		SessionID: s.id, UnitID: s.unitID, Site: s.site, UnitCode: s.unitCode, TypeCode: s.typeCode, AssociateID: s.associate, StationID: s.station,
		Capabilities: s.Capabilities(), Limits: s.limits, StartedAt: now, LicenceChecked: d.LicenceChecked, InspectionChecked: d.InspectionChecked,
		UnitStatus: unitStatusAfterSignOn, Version: s.version, UnitVersion: f.Unit.Version(),
	})
	return s, d, nil
}

// validate checks the facts that must hold before any state is looked at.
func (f SignOnFacts) validate() error {
	if !f.Associate.Valid() {
		return shared.ErrInvalidAssociateID
	}
	if f.Station != "" && !f.Station.Valid() {
		return shared.ErrInvalidStationID
	}
	if f.Unit == nil {
		return ErrUnitNotFound
	}
	if f.Type == nil {
		return equipment.ErrInvalidType
	}
	if f.Type.Code() != f.Unit.TypeCode() {
		return equipment.ErrTypeMismatch
	}
	if f.Policy == nil || f.Policy.Site() != f.Unit.Site() {
		return ErrInconsistentFacts
	}
	return nil
}

// checkUnit applies the refusals about the unit's own state. It returns the associate's existing session when the
// unit is in use by them.
func (f SignOnFacts) checkUnit() (*Session, error) {
	switch f.Unit.Status() {
	case equipment.StatusOutOfService:
		return nil, ErrUnitOutOfService
	case equipment.StatusInUse:
		return f.inUse()
	case equipment.StatusCharging:
		return nil, ErrUnitNotAvailable
	}
	if f.OnUnit != nil {
		return nil, ErrInconsistentFacts
	}
	if f.Unit.Status() == equipment.StatusAwaitingInspection && f.Policy.PreUseGate() {
		return nil, &InspectionRequired{}
	}
	return nil, nil
}

// inUse answers a sign-on to a unit that is in use: by this associate it is their session, by another it is a refusal.
func (f SignOnFacts) inUse() (*Session, error) {
	if f.OnUnit == nil || !f.OnUnit.Active() || f.OnUnit.unitID != f.Unit.ID() {
		return nil, ErrInconsistentFacts
	}
	if f.OnUnit.associate != f.Associate {
		return nil, ErrUnitInUse
	}
	return f.OnUnit, nil
}

// checkAssociate refuses an associate who is signed on to another unit.
func (f SignOnFacts) checkAssociate() error {
	if f.OfAssociate == nil {
		return nil
	}
	if !f.OfAssociate.Active() || f.OfAssociate.associate != f.Associate || f.OfAssociate.unitID == f.Unit.ID() {
		return ErrInconsistentFacts
	}
	return ErrAssociateAlreadySignedOn
}

// checkLicence reports whether the licence was checked and passed; it refuses when it does not.
func (f SignOnFacts) checkLicence(now time.Time) (bool, error) {
	if !f.Policy.LicenceCheck() || f.Type.Licence() == "" {
		return false, nil
	}
	if f.Licence != nil && (f.Licence.Associate() != f.Associate || f.Licence.Qualification() != f.Type.Licence()) {
		return false, ErrInconsistentFacts
	}
	switch licence.Decide(f.Licence, now) {
	case licence.Missing:
		return false, ErrLicenceMissing
	case licence.Expired:
		return false, ErrLicenceExpired
	case licence.NotYetValid:
		return false, ErrLicenceNotYetValid
	}
	return true, nil
}

// checkInspection reports whether the pass was checked and fresh; it refuses when it is not. Freshness is the
// inspection package's rule: strictly before the pass plus the site's validity.
func (f SignOnFacts) checkInspection(now time.Time) (bool, error) {
	if !f.Policy.PreUseGate() || !f.Type.RequiresPreUseCheck() {
		return false, nil
	}
	pass, has := f.Unit.LastPassAt()
	if !has {
		return false, &InspectionRequired{}
	}
	if !inspection.Fresh(&pass, now, f.Policy.InspectionValidityHours()) {
		until, _ := inspection.ValidUntil(&pass, f.Policy.InspectionValidityHours())
		return false, &InspectionRequired{HasPass: true, ValidUntil: until}
	}
	return true, nil
}
