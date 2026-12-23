// Package session is the equipment session: the span in which one associate is signed on to one unit of
// equipment. It owns the sign-on decision (the refusals, in a fixed order), the sign-off and the forced end with a
// reason, and keeps the unit's status machine in step: a session is ACTIVE exactly while its unit is IN_USE.
// At most one session is ACTIVE for a unit and for an associate. The package never reads a clock and does no
// I/O; the application supplies the facts a decision needs and the time.
package session
