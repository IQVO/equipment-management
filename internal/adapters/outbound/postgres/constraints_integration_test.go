//go:build integration

package postgres_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgconn"

	"github.com/claudioed/equipment-management/internal/testing/pgtest"
)

const (
	checkViolation  = "23514"
	uniqueViolation = "23505"
	restrictedByRow = "23001" // restrict_violation, raised by the append-only triggers
)

// Valid rows the refused ones are built from. Each statement of a case runs in one transaction that is rolled back.
const (
	aType        = `INSERT INTO equipment_types (code, name, class, capabilities, requires_pre_use_check, version) VALUES ('cart', 'Cart', 'MOBILE_AID', '{equip:cart}', false, 1)`
	aUnit        = `INSERT INTO equipment_units (id, site, code, type_code, status, version) VALUES ('u1', 'WH1', 'C-01', 'cart', 'AVAILABLE', 1)`
	aTemplate    = `INSERT INTO checklist_templates (template_id, version, title, items, published_at) VALUES ('pre-use', 1, 'Pre-use', '[{"code":"horn"}]', now())`
	anInspection = `INSERT INTO inspections (id, unit_id, site, template_id, template_version, associate_id, answers, result, failed_item_codes, recorded_at)
		VALUES ('i1', 'u1', 'WH1', 'pre-use', 1, 'A-1', '{"horn":"OK"}', 'PASS', '{}', now())`
	aPolicy  = `INSERT INTO site_policies (site, licence_check, pre_use_gate, inspection_validity_hours, session_max_hours, version) VALUES ('WH1', false, false, 8, 12, 1)`
	aSession = `INSERT INTO equipment_sessions (id, unit_id, site, unit_code, type_code, associate_id, capabilities, status, started_at, version)
		VALUES ('s1', 'u1', 'WH1', 'C-01', 'cart', 'A-1', '{equip:cart}', 'ACTIVE', now(), 1)`
	aKey     = `INSERT INTO idempotency_keys (key, fingerprint, status, created_at) VALUES ('k', 'fp', 201, now())`
	aLicence = `INSERT INTO licence_standings (associate_id, qualification, valid_from, revoked, version) VALUES ('A-1', 'reach-truck', now(), false, 1)`
)

// The database refuses what the domain refuses cheaply, and its two backstops of the sign-on and its two append-only
// tables do their job. Every case names the SQLSTATE it expects, so a constraint that is missing and one that is
// misnamed are both caught.
func TestTheSchemaRefusesWhatTheDomainRefusesCheaply(t *testing.T) {
	pool := pgtest.NewPool(t)
	for _, c := range []struct {
		name  string
		setup []string
		bad   string
		code  string
	}{
		{"type: unknown class", nil, `INSERT INTO equipment_types (code, name, class, capabilities, requires_pre_use_check, version) VALUES ('x', 'X', 'FORKLIFT', '{}', false, 1)`, checkViolation},
		{"type: version below one", nil, `INSERT INTO equipment_types (code, name, class, capabilities, requires_pre_use_check, version) VALUES ('x', 'X', 'DEVICE', '{}', false, 0)`, checkViolation},
		{"type: negative limit", nil, `INSERT INTO equipment_types (code, name, class, capabilities, requires_pre_use_check, version, max_load_kg) VALUES ('x', 'X', 'DEVICE', '{}', false, 1, -1)`, checkViolation},
		{"type: a template without a version", nil, `INSERT INTO equipment_types (code, name, class, capabilities, requires_pre_use_check, version, template_id) VALUES ('x', 'X', 'DEVICE', '{}', false, 1, 'pre-use')`, checkViolation},
		{"type: a version without a template", nil, `INSERT INTO equipment_types (code, name, class, capabilities, requires_pre_use_check, version, template_version) VALUES ('x', 'X', 'DEVICE', '{}', false, 1, 2)`, checkViolation},
		{"type: a powered truck that needs no check", nil, `INSERT INTO equipment_types (code, name, class, capabilities, requires_pre_use_check, version, licence_qualification) VALUES ('x', 'X', 'POWERED_TRUCK', '{}', false, 1, 'q')`, checkViolation},
		{"type: a powered truck with no licence", nil, `INSERT INTO equipment_types (code, name, class, capabilities, requires_pre_use_check, version) VALUES ('x', 'X', 'POWERED_TRUCK', '{}', true, 1)`, checkViolation},
		{"type: the code twice", []string{aType}, aType, uniqueViolation},

		{"unit: unknown status", nil, `INSERT INTO equipment_units (id, site, code, type_code, status, version) VALUES ('u2', 'WH1', 'C-02', 'cart', 'BROKEN', 1)`, checkViolation},
		{"unit: version below one", nil, `INSERT INTO equipment_units (id, site, code, type_code, status, version) VALUES ('u2', 'WH1', 'C-02', 'cart', 'AVAILABLE', 0)`, checkViolation},
		{"unit: out of service with no reason", nil, `INSERT INTO equipment_units (id, site, code, type_code, status, version, out_of_service_since) VALUES ('u2', 'WH1', 'C-02', 'cart', 'OUT_OF_SERVICE', 1, now())`, checkViolation},
		{"unit: out of service with no instant", nil, `INSERT INTO equipment_units (id, site, code, type_code, status, version, out_of_service_reason) VALUES ('u2', 'WH1', 'C-02', 'cart', 'OUT_OF_SERVICE', 1, 'REPAIR')`, checkViolation},
		{"unit: a reason while available", nil, `INSERT INTO equipment_units (id, site, code, type_code, status, version, out_of_service_reason, out_of_service_since) VALUES ('u2', 'WH1', 'C-02', 'cart', 'AVAILABLE', 1, 'REPAIR', now())`, checkViolation},
		{"unit: an unknown reason", nil, `INSERT INTO equipment_units (id, site, code, type_code, status, version, out_of_service_reason, out_of_service_since) VALUES ('u2', 'WH1', 'C-02', 'cart', 'OUT_OF_SERVICE', 1, 'CLEANING', now())`, checkViolation},
		{"unit: a pass while out of service", nil, `INSERT INTO equipment_units (id, site, code, type_code, status, version, out_of_service_reason, out_of_service_since, last_pass_at) VALUES ('u2', 'WH1', 'C-02', 'cart', 'OUT_OF_SERVICE', 1, 'REPAIR', now(), now())`, checkViolation},
		{"unit: a pass while awaiting inspection", nil, `INSERT INTO equipment_units (id, site, code, type_code, status, version, last_pass_at) VALUES ('u2', 'WH1', 'C-02', 'cart', 'AWAITING_INSPECTION', 1, now())`, checkViolation},
		{"unit: the natural key twice", []string{aUnit}, `INSERT INTO equipment_units (id, site, code, type_code, status, version) VALUES ('u2', 'WH1', 'C-01', 'cart', 'AVAILABLE', 1)`, uniqueViolation},
		{"unit: the id twice", []string{aUnit}, `INSERT INTO equipment_units (id, site, code, type_code, status, version) VALUES ('u1', 'WH1', 'C-09', 'cart', 'AVAILABLE', 1)`, uniqueViolation},

		{"template: version below one", nil, `INSERT INTO checklist_templates (template_id, version, title, items, published_at) VALUES ('p', 0, 'P', '[{}]', now())`, checkViolation},
		{"template: items that are not an array", nil, `INSERT INTO checklist_templates (template_id, version, title, items, published_at) VALUES ('p', 1, 'P', '{}', now())`, checkViolation},
		{"template: no items", nil, `INSERT INTO checklist_templates (template_id, version, title, items, published_at) VALUES ('p', 1, 'P', '[]', now())`, checkViolation},
		{"template: a published version is never updated", []string{aTemplate}, `UPDATE checklist_templates SET title = 'Other'`, restrictedByRow},
		{"template: a published version is never deleted", []string{aTemplate}, `DELETE FROM checklist_templates`, restrictedByRow},
		{"template: the version twice", []string{aTemplate}, aTemplate, uniqueViolation},

		{"inspection: unknown result", nil, `INSERT INTO inspections (id, unit_id, site, template_id, template_version, associate_id, answers, result, recorded_at) VALUES ('i2', 'u1', 'WH1', 'p', 1, 'A-1', '{}', 'MAYBE', now())`, checkViolation},
		{"inspection: answers that are not an object", nil, `INSERT INTO inspections (id, unit_id, site, template_id, template_version, associate_id, answers, result, recorded_at) VALUES ('i2', 'u1', 'WH1', 'p', 1, 'A-1', '[]', 'PASS', now())`, checkViolation},
		{"inspection: a failure with no failed item", nil, `INSERT INTO inspections (id, unit_id, site, template_id, template_version, associate_id, answers, result, recorded_at) VALUES ('i2', 'u1', 'WH1', 'p', 1, 'A-1', '{}', 'FAIL', now())`, checkViolation},
		{"inspection: a pass with a failed item", nil, `INSERT INTO inspections (id, unit_id, site, template_id, template_version, associate_id, answers, result, failed_item_codes, recorded_at) VALUES ('i2', 'u1', 'WH1', 'p', 1, 'A-1', '{}', 'PASS', '{horn}', now())`, checkViolation},
		{"inspection: template version below one", nil, `INSERT INTO inspections (id, unit_id, site, template_id, template_version, associate_id, answers, result, recorded_at) VALUES ('i2', 'u1', 'WH1', 'p', 0, 'A-1', '{}', 'PASS', now())`, checkViolation},
		{"inspection: a record is never updated", []string{anInspection}, `UPDATE inspections SET result = 'FAIL'`, restrictedByRow},
		{"inspection: a record is never deleted", []string{anInspection}, `DELETE FROM inspections`, restrictedByRow},

		{"policy: validity of zero hours", nil, `INSERT INTO site_policies VALUES ('WH1', false, false, 0, 12, 1)`, checkViolation},
		{"policy: validity of 25 hours", nil, `INSERT INTO site_policies VALUES ('WH1', false, false, 25, 12, 1)`, checkViolation},
		{"policy: a cap of zero hours", nil, `INSERT INTO site_policies VALUES ('WH1', false, false, 8, 0, 1)`, checkViolation},
		{"policy: a cap of 25 hours", nil, `INSERT INTO site_policies VALUES ('WH1', false, false, 8, 25, 1)`, checkViolation},
		{"policy: version below one", nil, `INSERT INTO site_policies VALUES ('WH1', false, false, 8, 12, 0)`, checkViolation},
		{"policy: the site twice", []string{aPolicy}, aPolicy, uniqueViolation},

		{"session: unknown status", nil, `INSERT INTO equipment_sessions (id, unit_id, site, unit_code, type_code, associate_id, capabilities, status, started_at, version) VALUES ('s2', 'u2', 'WH1', 'C-02', 'cart', 'A-2', '{}', 'PAUSED', now(), 1)`, checkViolation},
		{"session: ended with no end", nil, `INSERT INTO equipment_sessions (id, unit_id, site, unit_code, type_code, associate_id, capabilities, status, started_at, version) VALUES ('s2', 'u2', 'WH1', 'C-02', 'cart', 'A-2', '{}', 'ENDED', now(), 2)`, checkViolation},
		{"session: active with an end", nil, `INSERT INTO equipment_sessions (id, unit_id, site, unit_code, type_code, associate_id, capabilities, status, started_at, ended_at, ended_reason, version) VALUES ('s2', 'u2', 'WH1', 'C-02', 'cart', 'A-2', '{}', 'ACTIVE', now(), now(), 'OPERATOR', 1)`, checkViolation},
		{"session: ended before it started", nil, `INSERT INTO equipment_sessions (id, unit_id, site, unit_code, type_code, associate_id, capabilities, status, started_at, ended_at, ended_reason, version) VALUES ('s2', 'u2', 'WH1', 'C-02', 'cart', 'A-2', '{}', 'ENDED', now(), now() - interval '1 hour', 'OPERATOR', 2)`, checkViolation},
		{"session: an unknown reason", nil, `INSERT INTO equipment_sessions (id, unit_id, site, unit_code, type_code, associate_id, capabilities, status, started_at, ended_at, ended_reason, version) VALUES ('s2', 'u2', 'WH1', 'C-02', 'cart', 'A-2', '{}', 'ENDED', now(), now(), 'BORED', 2)`, checkViolation},
		{"session: a negative load limit", nil, `INSERT INTO equipment_sessions (id, unit_id, site, unit_code, type_code, associate_id, capabilities, status, started_at, version, max_load_kg) VALUES ('s2', 'u2', 'WH1', 'C-02', 'cart', 'A-2', '{}', 'ACTIVE', now(), 1, -1)`, checkViolation},
		{"session: a second active session on the unit", []string{aSession}, `INSERT INTO equipment_sessions (id, unit_id, site, unit_code, type_code, associate_id, capabilities, status, started_at, version) VALUES ('s2', 'u1', 'WH1', 'C-01', 'cart', 'A-2', '{}', 'ACTIVE', now(), 1)`, uniqueViolation},
		{"session: a second active session of the associate", []string{aSession}, `INSERT INTO equipment_sessions (id, unit_id, site, unit_code, type_code, associate_id, capabilities, status, started_at, version) VALUES ('s2', 'u2', 'WH1', 'C-02', 'cart', 'A-1', '{}', 'ACTIVE', now(), 1)`, uniqueViolation},

		{"licence: revoked with a window", nil, `INSERT INTO licence_standings (associate_id, qualification, valid_from, revoked, revoked_at, version) VALUES ('A-1', 'q', now(), true, now(), 1)`, checkViolation},
		{"licence: revoked with no instant", nil, `INSERT INTO licence_standings (associate_id, qualification, revoked, version) VALUES ('A-1', 'q', true, 1)`, checkViolation},
		{"licence: granted with no start", nil, `INSERT INTO licence_standings (associate_id, qualification, revoked, version) VALUES ('A-1', 'q', false, 1)`, checkViolation},
		{"licence: ending before it starts", nil, `INSERT INTO licence_standings (associate_id, qualification, valid_from, valid_until, revoked, version) VALUES ('A-1', 'q', now(), now() - interval '1 day', false, 1)`, checkViolation},
		{"licence: version below one", nil, `INSERT INTO licence_standings (associate_id, qualification, valid_from, revoked, version) VALUES ('A-1', 'q', now(), false, 0)`, checkViolation},
		{"licence: the key twice", []string{aLicence}, aLicence, uniqueViolation},

		{"feed: a second row", nil, `INSERT INTO licence_feed_state (id, last_applied_at) VALUES (2, now())`, checkViolation},
		{"processed event: the id twice", []string{`INSERT INTO processed_events VALUES ('e1', now())`}, `INSERT INTO processed_events VALUES ('e1', now())`, uniqueViolation},

		{"idempotency answer: an empty key", nil, `INSERT INTO idempotency_keys (key, fingerprint, status, created_at) VALUES ('', 'fp', 201, now())`, checkViolation},
		{"idempotency answer: a key of 129 characters", nil, `INSERT INTO idempotency_keys (key, fingerprint, status, created_at) VALUES (repeat('k', 129), 'fp', 201, now())`, checkViolation},
		{"idempotency answer: a status below 200", nil, `INSERT INTO idempotency_keys (key, fingerprint, status, created_at) VALUES ('k', 'fp', 199, now())`, checkViolation},
		{"idempotency answer: a 5xx is never stored", nil, `INSERT INTO idempotency_keys (key, fingerprint, status, created_at) VALUES ('k', 'fp', 500, now())`, checkViolation},
		{"idempotency answer: the key twice", []string{aKey}, aKey, uniqueViolation},
	} {
		t.Run(c.name, func(t *testing.T) {
			ctx := context.Background()
			tx, err := pool.Begin(ctx)
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = tx.Rollback(ctx) }()
			for _, s := range c.setup {
				if _, err := tx.Exec(ctx, s); err != nil {
					t.Fatalf("setup %q: %v", s, err)
				}
			}
			_, err = tx.Exec(ctx, c.bad)
			var pgErr *pgconn.PgError
			if !errors.As(err, &pgErr) || pgErr.Code != c.code {
				t.Fatalf("%s: error = %v, want SQLSTATE %s", c.bad, err, c.code)
			}
		})
	}
}

// What the schema must accept: the rows the cases above are built from, several ended sessions on one unit, and an
// ended session beside an active one. Without it a constraint that refuses everything would pass the cases above.
func TestTheSchemaAcceptsTheRowsTheCasesAreBuiltFrom(t *testing.T) {
	pool := pgtest.NewPool(t)
	ctx := context.Background()
	for _, s := range []string{
		aType, aUnit, aTemplate, anInspection, aPolicy, aSession, aLicence, aKey,
		`INSERT INTO equipment_sessions (id, unit_id, site, unit_code, type_code, associate_id, capabilities, status, started_at, ended_at, ended_reason, version)
			VALUES ('s2', 'u1', 'WH1', 'C-01', 'cart', 'A-1', '{}', 'ENDED', now() - interval '2 hours', now() - interval '1 hour', 'OPERATOR', 2),
			       ('s3', 'u1', 'WH1', 'C-01', 'cart', 'A-1', '{}', 'ENDED', now() - interval '4 hours', now() - interval '3 hours', 'SUPERVISOR', 2)`,
		`INSERT INTO licence_standings (associate_id, qualification, revoked, revoked_at, version) VALUES ('A-2', 'q', true, now(), 3)`,
		`INSERT INTO licence_feed_state (id, last_applied_at) VALUES (1, now())`,
	} {
		if _, err := pool.Exec(ctx, s); err != nil {
			t.Fatalf("%s: %v", strings.Join(strings.Fields(s), " "), err)
		}
	}
}
