package postgres

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/claudioed/equipment-management/internal/application/repository"
	"github.com/claudioed/equipment-management/internal/domain/inspection"
	"github.com/claudioed/equipment-management/internal/domain/shared"
)

// InspectionRepo is the pgx-backed ports.InspectionRepo. It is append-only: the statements of this file are an
// insert and two selects, and a trigger of the table refuses an update or a delete from anyone else.
type InspectionRepo struct{ pool *pgxpool.Pool }

// NewInspectionRepo constructs an InspectionRepo over pool.
func NewInspectionRepo(pool *pgxpool.Pool) *InspectionRepo { return &InspectionRepo{pool: pool} }

const (
	inspectionColumns = `id, unit_id, site, template_id, template_version, associate_id, answers, result, failed_item_codes,
		advisory_item_codes, recorded_at`

	insertInspection = `INSERT INTO inspections (` + inspectionColumns + `)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11) ON CONFLICT DO NOTHING`
	inspectionByID = `SELECT ` + inspectionColumns + ` FROM inspections WHERE id = $1`

	// The first page and the pages after a position are two statements, so each is a plain comparison for the planner.
	listInspections = `SELECT ` + inspectionColumns + ` FROM inspections WHERE unit_id = $1
		ORDER BY recorded_at DESC, id DESC LIMIT $2`
	listInspectionsAfter = `SELECT ` + inspectionColumns + ` FROM inspections WHERE unit_id = $1 AND (recorded_at, id) < ($3, $4)
		ORDER BY recorded_at DESC, id DESC LIMIT $2`
)

func scanInspection(row scanner) (inspection.InspectionSnapshot, error) {
	var (
		s       inspection.InspectionSnapshot
		answers []byte
		failed  []string
		advice  []string
		at      time.Time
	)
	if err := row.Scan(&s.ID, &s.UnitID, &s.Site, &s.TemplateID, &s.TemplateVersion, &s.Associate, &answers, &s.Result, &failed, &advice, &at); err != nil {
		return s, err
	}
	if err := json.Unmarshal(answers, &s.Answers); err != nil {
		return s, fmt.Errorf("%w: the answers of inspection %s: %w", inspection.ErrInvalidSnapshot, s.ID, err)
	}
	// The snapshot holds no list when there is none.
	if len(failed) > 0 {
		s.FailedItemCodes = failed
	}
	if len(advice) > 0 {
		s.AdvisoryItemCodes = advice
	}
	s.RecordedAt = utc(at)
	return s, nil
}

// Add implements ports.InspectionRepo: an id that exists is repository.ErrConcurrentUpdate.
func (r *InspectionRepo) Add(ctx context.Context, i *inspection.PreUseInspection) error {
	s := i.Snapshot()
	answers, err := json.Marshal(s.Answers)
	if err != nil {
		return fmt.Errorf("encode the answers of inspection %s: %w", s.ID, err)
	}
	failed, advice := s.FailedItemCodes, s.AdvisoryItemCodes
	if failed == nil {
		failed = []string{}
	}
	if advice == nil {
		advice = []string{}
	}
	tag, err := queryFor(ctx, r.pool).Exec(ctx, insertInspection, s.ID, s.UnitID, s.Site, s.TemplateID, s.TemplateVersion, s.Associate, answers, s.Result, failed, advice, s.RecordedAt)
	if err != nil {
		return fmt.Errorf("insert inspection %s: %w", s.ID, err)
	}
	if tag.RowsAffected() == 0 {
		return repository.ErrConcurrentUpdate
	}
	return nil
}

// Get implements ports.InspectionRepo.
func (r *InspectionRepo) Get(ctx context.Context, id shared.InspectionID) (*inspection.PreUseInspection, error) {
	s, err := scanInspection(queryFor(ctx, r.pool).QueryRow(ctx, inspectionByID, id.String()))
	if miss(err) {
		return nil, notFound("inspection " + id.String())
	}
	if err != nil {
		return nil, fmt.Errorf("read inspection %s: %w", id, err)
	}
	i, err := inspection.RestoreInspection(s)
	if err != nil {
		return nil, fmt.Errorf("inspection %s: %w", id, err)
	}
	return i, nil
}

// ListByUnit implements ports.InspectionRepo: newest first, keyset on (recorded_at, id), served by the index of the
// unit with no sort.
func (r *InspectionRepo) ListByUnit(ctx context.Context, f repository.InspectionFilter) ([]*inspection.PreUseInspection, error) {
	if f.Limit < 1 {
		return nil, repository.ErrInvalidFilter
	}
	q := queryFor(ctx, r.pool)
	var (
		rows pgx.Rows
		err  error
	)
	if f.After == nil {
		rows, err = q.Query(ctx, listInspections, f.UnitID.String(), f.Limit)
	} else {
		rows, err = q.Query(ctx, listInspectionsAfter, f.UnitID.String(), f.Limit, f.After.RecordedAt, f.After.ID.String())
	}
	if err != nil {
		return nil, fmt.Errorf("list inspections of unit %s: %w", f.UnitID, err)
	}
	snaps, err := collect(rows, scanInspection)
	if err != nil {
		return nil, fmt.Errorf("list inspections of unit %s: %w", f.UnitID, err)
	}
	out := make([]*inspection.PreUseInspection, 0, len(snaps))
	for _, s := range snaps {
		i, err := inspection.RestoreInspection(s)
		if err != nil {
			return nil, fmt.Errorf("inspection %s: %w", s.ID, err)
		}
		out = append(out, i)
	}
	return out, nil
}
