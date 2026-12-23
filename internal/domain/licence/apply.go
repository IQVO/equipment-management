package licence

import (
	"errors"
	"time"

	"github.com/claudioed/equipment-management/internal/domain/shared"
)

var (
	// ErrInvalidEvent is returned when an event breaks a rule: an invalid associate or qualification, a version
	// below 1, a grant without a start or one that ends at or before it starts, a revoke without an instant.
	ErrInvalidEvent = errors.New("licence event is invalid")
	// ErrKeyMismatch is returned when an event is for another associate or qualification than the standing.
	ErrKeyMismatch = errors.New("licence event is for another associate or qualification")
	// ErrInvalidSnapshot is returned when a stored standing breaks an invariant.
	ErrInvalidSnapshot = errors.New("stored licence standing breaks an invariant")
)

// Outcome is what applying an event did.
type Outcome string

const (
	// Applied means the event had a higher version than the standing, or the standing did not exist, and replaced it.
	Applied Outcome = "APPLIED"
	// StaleIgnored means the event had the version of the standing or a lower one, and changed nothing.
	StaleIgnored Outcome = "STALE_IGNORED"
	// Tombstoned means a revoke arrived for a key never seen: a revoked standing was created at its version, so a
	// grant of a lower version that arrives later is ignored.
	Tombstoned Outcome = "TOMBSTONED"
)

// Event is a grant or a revoke of one qualification of one associate. Only Granted and Revoked implement it.
type Event interface {
	key() (shared.AssociateID, shared.QualificationName)
	eventVersion() shared.Version
	validate() error
	standing() Standing
}

// Granted says an associate holds a qualification from ValidFrom to ValidUntil (zero: no end). Version is
// monotonic per (associate, qualification) across grants and revokes.
type Granted struct {
	Associate     shared.AssociateID
	Qualification shared.QualificationName
	ValidFrom     time.Time
	ValidUntil    time.Time
	Version       shared.Version
}

// Revoked says an associate no longer holds a qualification, effective At.
type Revoked struct {
	Associate     shared.AssociateID
	Qualification shared.QualificationName
	At            time.Time
	Version       shared.Version
}

func (e Granted) key() (shared.AssociateID, shared.QualificationName) {
	return e.Associate, e.Qualification
}
func (e Granted) eventVersion() shared.Version { return e.Version }
func (e Granted) validate() error {
	if !validKey(e.Associate, e.Qualification) || e.Version < 1 || e.ValidFrom.IsZero() || (!e.ValidUntil.IsZero() && !e.ValidUntil.After(e.ValidFrom)) {
		return ErrInvalidEvent
	}
	return nil
}
func (e Granted) standing() Standing {
	return Standing{associate: e.Associate, qualification: e.Qualification, validFrom: utc(e.ValidFrom), validUntil: utc(e.ValidUntil), version: e.Version}
}

func (e Revoked) key() (shared.AssociateID, shared.QualificationName) {
	return e.Associate, e.Qualification
}
func (e Revoked) eventVersion() shared.Version { return e.Version }
func (e Revoked) validate() error {
	if !validKey(e.Associate, e.Qualification) || e.Version < 1 || e.At.IsZero() {
		return ErrInvalidEvent
	}
	return nil
}
func (e Revoked) standing() Standing {
	return Standing{associate: e.Associate, qualification: e.Qualification, revoked: true, revokedAt: utc(e.At), version: e.Version}
}

func validKey(a shared.AssociateID, q shared.QualificationName) bool { return a.Valid() && q.Valid() }

// utc drops the zone and the monotonic reading, so two equal instants are equal values.
func utc(t time.Time) time.Time { return t.UTC().Round(0) }

// Apply folds an event into the standing of its key; current is nil when the key was never seen. The highest
// version wins and an equal or lower one is ignored, so any order of the events of one key, and any redelivery,
// leaves the same standing. A grant of a higher version after a revoke grants again, which a qualification may;
// a revoke of an unseen key is a tombstone. It is pure: the standing it returns is a new value.
func Apply(current *Standing, ev Event) (Standing, Outcome, error) {
	if err := ev.validate(); err != nil {
		return Standing{}, "", err
	}
	if current == nil {
		next := ev.standing()
		if next.revoked {
			return next, Tombstoned, nil
		}
		return next, Applied, nil
	}
	if a, q := ev.key(); a != current.associate || q != current.qualification {
		return Standing{}, "", ErrKeyMismatch
	}
	if ev.eventVersion() <= current.version {
		return *current, StaleIgnored, nil
	}
	return ev.standing(), Applied, nil
}
