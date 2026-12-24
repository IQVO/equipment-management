package http

import (
	"fmt"
	"math"
	"net/http"

	"github.com/claudioed/equipment-management/internal/application/usecases"
	"github.com/claudioed/equipment-management/internal/application/views"
	"github.com/claudioed/equipment-management/internal/domain/equipment"
)

// created answers 201 with the Location of the new resource and its body.
func created(w http.ResponseWriter, location string, body any) {
	w.Header().Set("Location", location)
	writeJSON(w, http.StatusCreated, body)
}

// limitsRequest are the optional limits of a type. A member that is present is a limit: 0 is no way to say "none" (leave
// the member out), so a zero or a negative one is refused, not read as absent.
type limitsRequest struct {
	MaxLoadKg      *whole   `json:"max_load_kg"`
	MaxLiftHeightM *float64 `json:"max_lift_height_m"`
	Positions      *whole   `json:"positions"`
}

// typeSpecRequest is what a person defines about a type, without its code.
type typeSpecRequest struct {
	Name                     string         `json:"name"`
	Class                    string         `json:"class"`
	Capabilities             []string       `json:"capabilities"`
	Limits                   *limitsRequest `json:"limits"`
	LicenceQualification     string         `json:"licence_qualification"`
	RequiresPreUseCheck      bool           `json:"requires_pre_use_check"`
	ChecklistTemplateID      string         `json:"checklist_template_id"`
	ChecklistTemplateVersion whole          `json:"checklist_template_version"`
}

// defineTypeRequest is the body of POST /equipment-types: the definition and the code that names it.
type defineTypeRequest struct {
	Code string `json:"code"`
	typeSpecRequest
}

// redefineTypeRequest is the body of PUT /equipment-types/{code}: the whole definition again, and the version of the
// type the caller read. The code is the path's.
type redefineTypeRequest struct {
	typeSpecRequest
	Version *whole `json:"version"`
}

// maxLiftHeightDecimetres mirrors the domain's ceiling so a huge number is refused before it is converted.
const maxLiftHeightDecimetres = 300

// liftHeightDecimetres converts metres with one decimal to the decimetres the domain holds. A height that is not a
// whole number of tenths of a metre, or is outside 0.1 to 30.0, is equipment.ErrInvalidLimits.
func liftHeightDecimetres(m float64) (int, error) {
	dm := math.Round(m * 10)
	if math.IsNaN(m) || math.IsInf(m, 0) || math.Abs(m*10-dm) > 1e-6 || dm < 1 || dm > maxLiftHeightDecimetres {
		return 0, fmt.Errorf("%w: max_lift_height_m must be from 0.1 to 30.0 in steps of 0.1", equipment.ErrInvalidLimits)
	}
	return int(dm), nil
}

func positive(name string, v *whole) (int, error) {
	if v == nil {
		return 0, nil
	}
	if *v < 1 {
		return 0, fmt.Errorf("%w: %s must be 1 or more when it is given", equipment.ErrInvalidLimits, name)
	}
	return int(*v), nil
}

// input converts the request to the use cases' input under code.
func (r typeSpecRequest) input(code string) (usecases.TypeInput, error) {
	in := usecases.TypeInput{
		Code: code, Name: r.Name, Class: r.Class, Capabilities: r.Capabilities, LicenceQualification: r.LicenceQualification,
		RequiresPreUseCheck: r.RequiresPreUseCheck, ChecklistTemplateID: r.ChecklistTemplateID, ChecklistTemplateVersion: int(r.ChecklistTemplateVersion),
	}
	if r.Limits == nil {
		return in, nil
	}
	var err error
	if in.MaxLoadKg, err = positive("max_load_kg", r.Limits.MaxLoadKg); err != nil {
		return in, err
	}
	if in.Positions, err = positive("positions", r.Limits.Positions); err != nil {
		return in, err
	}
	if r.Limits.MaxLiftHeightM != nil {
		if in.MaxLiftHeightDm, err = liftHeightDecimetres(*r.Limits.MaxLiftHeightM); err != nil {
			return in, err
		}
	}
	return in, nil
}

// limitsBody are the limits a type sets; a limit it does not set is left out.
type limitsBody struct {
	MaxLoadKg      int     `json:"max_load_kg,omitempty"`
	MaxLiftHeightM float64 `json:"max_lift_height_m,omitempty"`
	Positions      int     `json:"positions,omitempty"`
}

// typeBody is an equipment type. The capabilities always include the type's own equip: capability.
type typeBody struct {
	Code                     string      `json:"code"`
	Name                     string      `json:"name"`
	Class                    string      `json:"class"`
	Capabilities             []string    `json:"capabilities"`
	Limits                   *limitsBody `json:"limits,omitempty"`
	LicenceQualification     string      `json:"licence_qualification,omitempty"`
	RequiresPreUseCheck      bool        `json:"requires_pre_use_check"`
	ChecklistTemplateID      string      `json:"checklist_template_id,omitempty"`
	ChecklistTemplateVersion int         `json:"checklist_template_version,omitempty"`
	Version                  int64       `json:"version"`
}

func toTypeBody(v views.TypeView) typeBody {
	b := typeBody{
		Code: v.Code, Name: v.Name, Class: v.Class, Capabilities: v.Capabilities, LicenceQualification: v.LicenceQualification,
		RequiresPreUseCheck: v.RequiresPreUseCheck, ChecklistTemplateID: v.ChecklistTemplateID, ChecklistTemplateVersion: v.ChecklistTemplateVersion,
		Version: v.Version,
	}
	b.Limits = limitsOf(v.Limits)
	return b
}

// limitsOf is the limits a type sets, or nil when it sets none.
func limitsOf(l views.LimitsView) *limitsBody {
	if l.MaxLoadKg == 0 && l.MaxLiftHeightDm == 0 && l.Positions == 0 {
		return nil
	}
	return &limitsBody{MaxLoadKg: l.MaxLoadKg, MaxLiftHeightM: float64(l.MaxLiftHeightDm) / 10, Positions: l.Positions}
}

// typeListBody is a page of types.
type typeListBody struct {
	Items      []typeBody `json:"items"`
	NextCursor string     `json:"nextCursor,omitempty"`
}
