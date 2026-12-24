//go:build integration

package postgres_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/claudioed/equipment-management/internal/adapters/outbound/postgres"
	"github.com/claudioed/equipment-management/internal/application/repository"
	"github.com/claudioed/equipment-management/internal/domain/equipment"
	"github.com/claudioed/equipment-management/internal/domain/inspection"
	"github.com/claudioed/equipment-management/internal/domain/licence"
	"github.com/claudioed/equipment-management/internal/domain/policy"
	"github.com/claudioed/equipment-management/internal/domain/session"
)

// A row the schema lets in but the domain refuses (an id that is not a UUID, a code with a space, items that are not
// the shape the template stores) is reported by every path that reads it as the domain's ErrInvalidSnapshot, wrapped
// with the key; no path panics and none hands out a half-restored aggregate.
func TestEveryReadPathReportsACorruptRowAsAnInvalidSnapshot(t *testing.T) {
	pool := newLeakSafePool(t)
	ctx := context.Background()
	for _, s := range []string{
		`INSERT INTO equipment_types (code, name, class, capabilities, requires_pre_use_check, version) VALUES ('bad code', 'X', 'MOBILE_AID', '{equip:cart}', false, 1)`,
		`INSERT INTO equipment_units (id, site, code, type_code, status, version) VALUES ('not-a-uuid', 'WH1', 'C-01', 'cart', 'AVAILABLE', 1)`,
		`INSERT INTO checklist_templates (template_id, version, title, items, published_at) VALUES ('pre-use', 1, 'P', '[1]', now()), ('pre-use', 2, 'P', '[{"code":"BAD CODE","text":"x","required":true}]', now())`,
		`INSERT INTO inspections (id, unit_id, site, template_id, template_version, associate_id, answers, result, recorded_at) VALUES ('i-1', 'not-a-uuid', 'WH1', 'p', 1, 'A-1', '{"horn":5}', 'PASS', now()), ('i-2', 'not-a-uuid', 'WH1', 'p', 1, 'A-1', '{"horn":"MAYBE"}', 'PASS', now())`,
		`INSERT INTO site_policies VALUES (' padded ', false, false, 8, 12, 1)`,
		`INSERT INTO equipment_sessions (id, unit_id, site, unit_code, type_code, associate_id, capabilities, status, started_at, version) VALUES ('bad-session', 'not-a-uuid', 'WH1', 'C-01', 'cart', 'A-1', '{}', 'ACTIVE', now(), 1)`,
		`INSERT INTO licence_standings (associate_id, qualification, valid_from, revoked, version) VALUES ('', 'q', now(), false, 1)`,
	} {
		if _, err := pool.Exec(ctx, s); err != nil {
			t.Fatalf("%s: %v", s, err)
		}
	}
	types, units, templates := postgres.NewTypeRepo(pool), postgres.NewUnitRepo(pool), postgres.NewTemplateRepo(pool)
	inspections, policies := postgres.NewInspectionRepo(pool), postgres.NewPolicyRepo(pool)
	sessions, licences := postgres.NewSessionRepo(pool), postgres.NewLicenceRepo(pool)
	// The locking reads run in a unit of work, the others without one.
	in := watched(t, pool)
	for _, c := range []struct {
		name string
		want error
		read func(context.Context) error
	}{
		{"type Get", equipment.ErrInvalidSnapshot, func(ctx context.Context) error { _, err := types.Get(ctx, "bad code"); return err }},
		{"type GetForUpdate", equipment.ErrInvalidSnapshot, func(ctx context.Context) error { _, err := types.GetForUpdate(ctx, "bad code"); return err }},
		{"type GetForShare", equipment.ErrInvalidSnapshot, func(ctx context.Context) error { _, err := types.GetForShare(ctx, "bad code"); return err }},
		{"type List", equipment.ErrInvalidSnapshot, func(ctx context.Context) error {
			_, err := types.List(ctx, repository.TypeFilter{Limit: 10})
			return err
		}},
		{"unit Get", equipment.ErrInvalidSnapshot, func(ctx context.Context) error { _, err := units.Get(ctx, "not-a-uuid"); return err }},
		{"unit GetForUpdate", equipment.ErrInvalidSnapshot, func(ctx context.Context) error { _, err := units.GetForUpdate(ctx, "not-a-uuid"); return err }},
		{"unit GetByKey", equipment.ErrInvalidSnapshot, func(ctx context.Context) error { _, err := units.GetByKey(ctx, "WH1", "C-01"); return err }},
		{"unit GetByKeyForUpdate", equipment.ErrInvalidSnapshot, func(ctx context.Context) error {
			_, err := units.GetByKeyForUpdate(ctx, "WH1", "C-01")
			return err
		}},
		{"unit List", equipment.ErrInvalidSnapshot, func(ctx context.Context) error {
			_, err := units.List(ctx, repository.UnitFilter{Site: "WH1", Limit: 10})
			return err
		}},
		{"template Get, items that are not objects", inspection.ErrInvalidSnapshot, func(ctx context.Context) error { _, err := templates.Get(ctx, "pre-use", 1); return err }},
		{"template Get, an invalid item code", inspection.ErrInvalidSnapshot, func(ctx context.Context) error { _, err := templates.Get(ctx, "pre-use", 2); return err }},
		{"template Latest", inspection.ErrInvalidSnapshot, func(ctx context.Context) error { _, err := templates.Latest(ctx, "pre-use"); return err }},
		{"inspection Get, answers that are not strings", inspection.ErrInvalidSnapshot, func(ctx context.Context) error { _, err := inspections.Get(ctx, "i-1"); return err }},
		{"inspection Get, an unknown answer", inspection.ErrInvalidSnapshot, func(ctx context.Context) error { _, err := inspections.Get(ctx, "i-2"); return err }},
		{"inspection ListByUnit", inspection.ErrInvalidSnapshot, func(ctx context.Context) error {
			_, err := inspections.ListByUnit(ctx, repository.InspectionFilter{UnitID: "not-a-uuid", Limit: 10})
			return err
		}},
		{"policy Get", policy.ErrInvalidSnapshot, func(ctx context.Context) error { _, err := policies.Get(ctx, " padded "); return err }},
		{"session Get", session.ErrInvalidSnapshot, func(ctx context.Context) error { _, err := sessions.Get(ctx, "bad-session"); return err }},
		{"session GetForUpdate", session.ErrInvalidSnapshot, func(ctx context.Context) error { _, err := sessions.GetForUpdate(ctx, "bad-session"); return err }},
		{"session ActiveByUnit", session.ErrInvalidSnapshot, func(ctx context.Context) error { _, err := sessions.ActiveByUnit(ctx, "not-a-uuid"); return err }},
		{"session ActiveByUnitForUpdate", session.ErrInvalidSnapshot, func(ctx context.Context) error {
			_, err := sessions.ActiveByUnitForUpdate(ctx, "not-a-uuid")
			return err
		}},
		{"session ActiveByAssociate", session.ErrInvalidSnapshot, func(ctx context.Context) error { _, err := sessions.ActiveByAssociate(ctx, "A-1"); return err }},
		{"session List", session.ErrInvalidSnapshot, func(ctx context.Context) error {
			_, err := sessions.List(ctx, repository.SessionFilter{Site: "WH1", Limit: 10})
			return err
		}},
		{"session ListActive", session.ErrInvalidSnapshot, func(ctx context.Context) error {
			_, err := sessions.ListActive(ctx, repository.ActiveFilter{Site: "WH1", StartedAtOrBefore: time.Now().Add(time.Hour), Limit: 10})
			return err
		}},
		{"licence Get", licence.ErrInvalidSnapshot, func(ctx context.Context) error { _, err := licences.Get(ctx, "", "q"); return err }},
		{"licence GetForShare", licence.ErrInvalidSnapshot, func(ctx context.Context) error { _, err := licences.GetForShare(ctx, "", "q"); return err }},
		{"licence GetForUpdate", licence.ErrInvalidSnapshot, func(ctx context.Context) error { _, err := licences.GetForUpdate(ctx, "", "q"); return err }},
	} {
		t.Run(c.name, func(t *testing.T) {
			err := in.Do(ctx, c.read)
			if !errors.Is(err, c.want) {
				t.Fatalf("error = %v, want %v", err, c.want)
			}
		})
	}
}
