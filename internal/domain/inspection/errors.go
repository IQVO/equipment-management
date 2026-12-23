package inspection

import "errors"

var (
	// ErrInvalidItemCode is returned when an item code is not 1..40 characters of a-z 0-9 -, starting with a
	// lower-case letter or digit.
	ErrInvalidItemCode = errors.New("item code must be 1..40 characters of a-z 0-9 -, starting with a lower-case letter or digit")
	// ErrInvalidAnswer is returned when an answer is not OK, DEFECT or NOT_APPLICABLE.
	ErrInvalidAnswer = errors.New("answer must be OK, DEFECT or NOT_APPLICABLE")
	// ErrInvalidTemplate is returned when a checklist template breaks an invariant: its identity, version, title or
	// items, or a missing template.
	ErrInvalidTemplate = errors.New("checklist template is invalid")
	// ErrTemplateVersionGap is returned when a version above 1 is published and the version before it is not.
	ErrTemplateVersionGap = errors.New("the version before this one is not published")
	// ErrTemplateVersionImmutable is returned when a published version is published again with other content.
	ErrTemplateVersionImmutable = errors.New("a published template version is immutable")
	// ErrTemplateMismatch is returned when two templates that are compared are not the same id and version.
	ErrTemplateMismatch = errors.New("the templates are not the same id and version")
	// ErrRequiredItemUnanswered is returned when a required item of the template has no answer.
	ErrRequiredItemUnanswered = errors.New("a required item is not answered")
	// ErrUnknownItem is returned when an answer names an item the template does not list.
	ErrUnknownItem = errors.New("the answer names an item the template does not list")
	// ErrNotApplicableNotAllowed is returned when an item that does not allow NOT_APPLICABLE is answered so.
	ErrNotApplicableNotAllowed = errors.New("the item cannot be answered NOT_APPLICABLE")
	// ErrInvalidInspection is returned when a submission has an invalid identity, site, associate or time; the
	// cause is wrapped.
	ErrInvalidInspection = errors.New("pre-use inspection is invalid")
	// ErrInvalidUnitState is returned when the unit facts given to an event are not a state the inspection result
	// leaves a unit in.
	ErrInvalidUnitState = errors.New("the unit state does not follow from the inspection result")
	// ErrInvalidValidity is returned when a validity window is not 1..24 hours.
	ErrInvalidValidity = errors.New("inspection validity must be 1..24 hours")
	// ErrInvalidSnapshot is returned when a stored template or inspection breaks an invariant; the cause is
	// wrapped when there is one.
	ErrInvalidSnapshot = errors.New("stored record breaks an invariant")
)
