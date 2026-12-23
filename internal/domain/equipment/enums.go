package equipment

// Class is the closed set of kinds of equipment a type may be.
type Class string

const (
	// ClassPoweredTruck is a powered industrial truck: it needs a licence and a pre-use check.
	ClassPoweredTruck Class = "POWERED_TRUCK"
	// ClassMobileAid is a hand-moved aid such as a cart or a jack.
	ClassMobileAid Class = "MOBILE_AID"
	// ClassDevice is a handheld or wearable device.
	ClassDevice Class = "DEVICE"
)

// Valid reports whether the class is one of the three.
func (c Class) Valid() bool {
	return c == ClassPoweredTruck || c == ClassMobileAid || c == ClassDevice
}

// Status is the closed set of states a unit is in.
type Status string

const (
	// StatusAvailable is a unit that can be signed on.
	StatusAvailable Status = "AVAILABLE"
	// StatusInUse is a unit with an open session.
	StatusInUse Status = "IN_USE"
	// StatusAwaitingInspection is a unit that has not passed a pre-use check since it was registered or since
	// it last left service. It is a status for counts, not the sign-on gate.
	StatusAwaitingInspection Status = "AWAITING_INSPECTION"
	// StatusOutOfService is a unit taken out of use for a reason; it carries that reason and the instant.
	StatusOutOfService Status = "OUT_OF_SERVICE"
	// StatusCharging is a unit on its charger; it refuses sign-on.
	StatusCharging Status = "CHARGING"
)

// Valid reports whether the status is one of the five.
func (s Status) Valid() bool {
	switch s {
	case StatusAvailable, StatusInUse, StatusAwaitingInspection, StatusOutOfService, StatusCharging:
		return true
	}
	return false
}

// OutOfServiceReason is the closed set of reasons a unit is out of service. It is a code, never free text.
type OutOfServiceReason string

const (
	// ReasonFailedInspection is set by a failed pre-use inspection.
	ReasonFailedInspection OutOfServiceReason = "FAILED_INSPECTION"
	// ReasonDefectReported is set by a defect report from the operator.
	ReasonDefectReported OutOfServiceReason = "DEFECT_REPORTED"
	// ReasonRepair is a unit waiting for or under repair.
	ReasonRepair OutOfServiceReason = "REPAIR"
	// ReasonDamage is a unit that was damaged.
	ReasonDamage OutOfServiceReason = "DAMAGE"
	// ReasonMaintenance is planned maintenance.
	ReasonMaintenance OutOfServiceReason = "MAINTENANCE"
	// ReasonOther is any other reason.
	ReasonOther OutOfServiceReason = "OTHER"
)

// Valid reports whether the reason is one of the six.
func (r OutOfServiceReason) Valid() bool {
	return r == ReasonFailedInspection || r == ReasonDefectReported || r.Commandable()
}

// Commandable reports whether a person may name the reason when taking a unit out of service. The other two
// are set by the inspection and by the defect report.
func (r OutOfServiceReason) Commandable() bool {
	return r == ReasonRepair || r == ReasonDamage || r == ReasonMaintenance || r == ReasonOther
}
