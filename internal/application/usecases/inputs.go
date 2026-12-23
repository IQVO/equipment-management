package usecases

import (
	"github.com/claudioed/equipment-management/internal/domain/equipment"
	"github.com/claudioed/equipment-management/internal/domain/inspection"
	"github.com/claudioed/equipment-management/internal/domain/shared"
)

// TypeInput is what a person defines about a type, as plain values. A zero limit is absent and an empty licence or
// checklist is none. The lift height is in decimetres, as the domain holds it.
type TypeInput struct {
	Code                     string
	Name                     string
	Class                    string
	Capabilities             []string
	MaxLoadKg                int
	MaxLiftHeightDm          int
	Positions                int
	LicenceQualification     string
	RequiresPreUseCheck      bool
	ChecklistTemplateID      string
	ChecklistTemplateVersion int
}

// definition converts the input; the domain checks every value.
func (in TypeInput) definition() equipment.TypeDefinition {
	caps := make([]shared.Capability, len(in.Capabilities))
	for i, c := range in.Capabilities {
		caps[i] = shared.Capability(c)
	}
	return equipment.TypeDefinition{
		Code: shared.TypeCode(in.Code), Name: in.Name, Class: equipment.Class(in.Class), Capabilities: caps,
		Limits:  equipment.Limits{MaxLoadKg: in.MaxLoadKg, MaxLiftHeightDm: in.MaxLiftHeightDm, Positions: in.Positions},
		Licence: shared.QualificationName(in.LicenceQualification), RequiresPreUseCheck: in.RequiresPreUseCheck,
		Checklist: equipment.Checklist{TemplateID: shared.TemplateID(in.ChecklistTemplateID), Version: in.ChecklistTemplateVersion},
	}
}

// ItemInput is one item of a checklist as an author writes it.
type ItemInput struct {
	Code               string
	Text               string
	Required           bool
	AllowNotApplicable bool
}

// TemplateInput is one version of a checklist as an author writes it.
type TemplateInput struct {
	ID      string
	Version int
	Title   string
	Items   []ItemInput
}

func (in TemplateInput) definition() inspection.TemplateDefinition {
	items := make([]inspection.Item, len(in.Items))
	for i, it := range in.Items {
		items[i] = inspection.Item{Code: inspection.ItemCode(it.Code), Text: it.Text, Required: it.Required, AllowNotApplicable: it.AllowNotApplicable}
	}
	return inspection.TemplateDefinition{ID: shared.TemplateID(in.ID), Version: in.Version, Title: in.Title, Items: items}
}

// SubmitInspectionInput is a pre-use inspection as the inspector submits it: the unit, who inspected, the version of
// the checklist that was answered and one answer code per item.
type SubmitInspectionInput struct {
	Site            string
	UnitCode        string
	AssociateID     string
	TemplateVersion int
	Answers         map[string]string
}

func (in SubmitInspectionInput) answers() map[inspection.ItemCode]inspection.Answer {
	out := make(map[inspection.ItemCode]inspection.Answer, len(in.Answers))
	for code, a := range in.Answers {
		out[inspection.ItemCode(code)] = inspection.Answer(a)
	}
	return out
}

// ListTypesQuery selects a page of types: all, or those of one class. Limit 0 is the default page size.
type ListTypesQuery struct {
	Class  string
	Limit  int
	Cursor string
}

// ListUnitsQuery selects a page of the units of one site, optionally of one type or one status.
type ListUnitsQuery struct {
	Site     string
	TypeCode string
	Status   string
	Limit    int
	Cursor   string
}

// ListInspectionsQuery selects a page of the inspections of one unit, newest first.
type ListInspectionsQuery struct {
	Site     string
	UnitCode string
	Limit    int
	Cursor   string
}
