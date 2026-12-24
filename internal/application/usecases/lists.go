package usecases

import (
	"fmt"
	"time"

	"github.com/claudioed/equipment-management/internal/application/paging"
	"github.com/claudioed/equipment-management/internal/application/repository"
	"github.com/claudioed/equipment-management/internal/domain/equipment"
	"github.com/claudioed/equipment-management/internal/domain/inspection"
	"github.com/claudioed/equipment-management/internal/domain/shared"
)

// invalidQuery wraps the cause of a bad query.
func invalidQuery(cause error) error { return fmt.Errorf("%w: %w", ErrInvalidQuery, cause) }

// pageSize is the limit a list query asks for, and one more row than that to read, which tells whether a next page
// exists.
func pageSize(requested int) (limit, fetch int, err error) {
	limit, err = paging.Limit(requested)
	if err != nil {
		return 0, 0, invalidQuery(err)
	}
	return limit, limit + 1, nil
}

func typeCursor(token string) (shared.TypeCode, error) {
	if token == "" {
		return "", nil
	}
	parts, err := paging.Decode(token, 1)
	if err != nil {
		return "", invalidQuery(err)
	}
	if !shared.TypeCode(parts[0]).Valid() {
		return "", invalidQuery(paging.ErrInvalidCursor)
	}
	return shared.TypeCode(parts[0]), nil
}

func templateCursor(token string) (shared.TemplateID, error) {
	if token == "" {
		return "", nil
	}
	parts, err := paging.Decode(token, 1)
	if err != nil {
		return "", invalidQuery(err)
	}
	if !shared.TemplateID(parts[0]).Valid() {
		return "", invalidQuery(paging.ErrInvalidCursor)
	}
	return shared.TemplateID(parts[0]), nil
}

func unitCursor(token string) (shared.UnitCode, error) {
	if token == "" {
		return "", nil
	}
	parts, err := paging.Decode(token, 1)
	if err != nil {
		return "", invalidQuery(err)
	}
	if !shared.UnitCode(parts[0]).Valid() {
		return "", invalidQuery(paging.ErrInvalidCursor)
	}
	return shared.UnitCode(parts[0]), nil
}

func inspectionCursor(token string) (*repository.InspectionAfter, error) {
	if token == "" {
		return nil, nil
	}
	parts, err := paging.Decode(token, 2)
	if err != nil {
		return nil, invalidQuery(err)
	}
	at, perr := time.Parse(time.RFC3339Nano, parts[0])
	id := shared.InspectionID(parts[1])
	if perr != nil || !id.Valid() {
		return nil, invalidQuery(paging.ErrInvalidCursor)
	}
	return &repository.InspectionAfter{RecordedAt: at, ID: id}, nil
}

func inspectionToken(i *inspection.PreUseInspection) string {
	return paging.Encode(i.RecordedAt().UTC().Format(time.RFC3339Nano), i.ID().String())
}

func classFilter(class string) (equipment.Class, error) {
	if class != "" && !equipment.Class(class).Valid() {
		return "", invalidQuery(fmt.Errorf("class %q is not POWERED_TRUCK, MOBILE_AID or DEVICE", class))
	}
	return equipment.Class(class), nil
}

func statusFilter(status string) (equipment.Status, error) {
	if status != "" && !equipment.Status(status).Valid() {
		return "", invalidQuery(fmt.Errorf("status %q is not a unit status", status))
	}
	return equipment.Status(status), nil
}
