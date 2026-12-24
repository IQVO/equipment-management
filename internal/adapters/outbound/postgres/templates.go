package postgres

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/claudioed/equipment-management/internal/application/repository"
	"github.com/claudioed/equipment-management/internal/domain/inspection"
	"github.com/claudioed/equipment-management/internal/domain/shared"
)

// TemplateRepo is the pgx-backed ports.TemplateRepo. A published (id, version) never changes: there is no update,
// and a trigger of the table refuses one.
type TemplateRepo struct{ pool *pgxpool.Pool }

// NewTemplateRepo constructs a TemplateRepo over pool.
func NewTemplateRepo(pool *pgxpool.Pool) *TemplateRepo { return &TemplateRepo{pool: pool} }

const (
	templateColumns = `template_id, version, title, items, published_at`

	insertTemplate = `INSERT INTO checklist_templates (` + templateColumns + `) VALUES ($1, $2, $3, $4, $5) ON CONFLICT DO NOTHING`
	templateByKey  = `SELECT ` + templateColumns + ` FROM checklist_templates WHERE template_id = $1 AND version = $2`
	// ListLatest: the latest version of each id, by id, from the primary key's order with no sort.
	listLatestTemplates = `SELECT DISTINCT ON (template_id) ` + templateColumns + ` FROM checklist_templates WHERE template_id > $1
		ORDER BY template_id, version DESC LIMIT $2`
	latestTemplate = `SELECT ` + templateColumns + ` FROM checklist_templates WHERE template_id = $1 ORDER BY version DESC LIMIT 1`
)

// itemJSON is one item as the items column holds it, in the author's order.
type itemJSON struct {
	Code               string `json:"code"`
	Text               string `json:"text"`
	Required           bool   `json:"required"`
	AllowNotApplicable bool   `json:"allow_not_applicable"`
}

func scanTemplate(row scanner) (inspection.TemplateSnapshot, error) {
	var (
		s     inspection.TemplateSnapshot
		items []byte
		at    time.Time
	)
	if err := row.Scan(&s.ID, &s.Version, &s.Title, &items, &at); err != nil {
		return s, err
	}
	var decoded []itemJSON
	if err := json.Unmarshal(items, &decoded); err != nil {
		return s, fmt.Errorf("%w: the items of %s version %d: %w", inspection.ErrInvalidSnapshot, s.ID, s.Version, err)
	}
	s.Items = make([]inspection.ItemSnapshot, len(decoded))
	for i, it := range decoded {
		s.Items[i] = inspection.ItemSnapshot{Code: it.Code, Text: it.Text, Required: it.Required, AllowNotApplicable: it.AllowNotApplicable}
	}
	s.PublishedAt = utc(at)
	return s, nil
}

// Add implements ports.TemplateRepo: a (id, version) that exists is repository.ErrConcurrentUpdate.
func (r *TemplateRepo) Add(ctx context.Context, t *inspection.Template) error {
	s := t.Snapshot()
	items := make([]itemJSON, len(s.Items))
	for i, it := range s.Items {
		items[i] = itemJSON{Code: it.Code, Text: it.Text, Required: it.Required, AllowNotApplicable: it.AllowNotApplicable}
	}
	encoded, err := json.Marshal(items)
	if err != nil {
		return fmt.Errorf("encode the items of %s version %d: %w", s.ID, s.Version, err)
	}
	tag, err := queryFor(ctx, r.pool).Exec(ctx, insertTemplate, s.ID, s.Version, s.Title, encoded, s.PublishedAt)
	if err != nil {
		return fmt.Errorf("insert template %s version %d: %w", s.ID, s.Version, err)
	}
	if tag.RowsAffected() == 0 {
		return repository.ErrConcurrentUpdate
	}
	return nil
}

func (r *TemplateRepo) one(ctx context.Context, what, sql string, args ...any) (*inspection.Template, error) {
	s, err := scanTemplate(queryFor(ctx, r.pool).QueryRow(ctx, sql, args...))
	if miss(err) {
		return nil, notFound(what)
	}
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", what, err)
	}
	t, err := inspection.RestoreTemplate(s)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", what, err)
	}
	return t, nil
}

// Get implements ports.TemplateRepo.
func (r *TemplateRepo) Get(ctx context.Context, id shared.TemplateID, version int) (*inspection.Template, error) {
	// The version column is an int4 and a version starts at 1: a number outside that range names nothing published, and
	// the driver would refuse to encode it.
	if version < 1 || version > math.MaxInt32 {
		return nil, notFound(fmt.Sprintf("template %s version %d", id, version))
	}
	return r.one(ctx, fmt.Sprintf("template %s version %d", id, version), templateByKey, id.String(), version)
}

// Latest implements ports.TemplateRepo.
func (r *TemplateRepo) Latest(ctx context.Context, id shared.TemplateID) (*inspection.Template, error) {
	return r.one(ctx, "template "+id.String(), latestTemplate, id.String())
}

// ListLatest implements ports.TemplateRepo.
func (r *TemplateRepo) ListLatest(ctx context.Context, f repository.TemplateFilter) ([]*inspection.Template, error) {
	if f.Limit < 1 {
		return nil, repository.ErrInvalidFilter
	}
	rows, err := queryFor(ctx, r.pool).Query(ctx, listLatestTemplates, f.After.String(), f.Limit)
	if err != nil {
		return nil, fmt.Errorf("list templates: %w", err)
	}
	snaps, err := collect(rows, scanTemplate)
	if err != nil {
		return nil, fmt.Errorf("list templates: %w", err)
	}
	out := make([]*inspection.Template, 0, len(snaps))
	for _, s := range snaps {
		t, err := inspection.RestoreTemplate(s)
		if err != nil {
			return nil, fmt.Errorf("template %s version %d: %w", s.ID, s.Version, err)
		}
		out = append(out, t)
	}
	return out, nil
}
