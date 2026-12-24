// Package repocontract is the behavioural contract every implementation of the outbound ports must satisfy: the
// in-memory twin and the Postgres adapter of a later change both run it, so they cannot drift apart. A factory
// hands the suite one fresh, empty implementation per test.
//
// The suite is split by concern to stay under the fleet's 300-line cap: this file holds the harness and the shared
// builders; types_contract.go the type repository; units_contract.go and units_paging_contract.go the unit
// repository's keys, version guard, listing and filters; templates_contract.go the checklist templates;
// inspections_contract.go the append-only inspections and their keyset order; policies_contract.go the site policy;
// uow_contract.go the unit of work, its panics and the event sink; concurrency_contract.go racing writers.
package repocontract

import (
	"fmt"
	"testing"
	"time"

	"github.com/claudioed/equipment-management/internal/application/ports"
	"github.com/claudioed/equipment-management/internal/domain/equipment"
	"github.com/claudioed/equipment-management/internal/domain/inspection"
	"github.com/claudioed/equipment-management/internal/domain/policy"
	"github.com/claudioed/equipment-management/internal/domain/session"
	"github.com/claudioed/equipment-management/internal/domain/shared"
)

// Env is one fresh, empty implementation under test.
type Env struct {
	Types       ports.TypeRepo
	Units       ports.UnitRepo
	Templates   ports.TemplateRepo
	Inspections ports.InspectionRepo
	Policies    ports.PolicyRepo
	Sessions    ports.SessionRepo
	Licences    ports.LicenceRepo
	Feed        ports.LicenceFeed
	Processed   ports.ProcessedEvents
	// Idempotency is the store of answers kept under an Idempotency-Key.
	Idempotency ports.IdempotencyStore
	UoW         ports.UnitOfWork
	Events      ports.EventSink
	// Recorded returns the names of the events appended and committed so far, in order.
	Recorded func(t *testing.T) []string
}

// Factory builds a fresh Env per test.
type Factory func(t *testing.T) Env

// Run executes the whole contract.
func Run(t *testing.T, f Factory) {
	t.Helper()
	RunTypeRepoContract(t, f)
	RunUnitRepoContract(t, f)
	RunTemplateRepoContract(t, f)
	RunInspectionRepoContract(t, f)
	RunPolicyRepoContract(t, f)
	RunSessionRepoContract(t, f)
	RunSessionListContract(t, f)
	RunSessionRaceContract(t, f)
	RunLicenceRepoContract(t, f)
	RunProcessedEventsContract(t, f)
	RunIdempotencyContract(t, f)
	RunUnitOfWorkContract(t, f)
	RunConcurrencyContract(t, f)
}

// created is the instant every aggregate of the suite is built at.
var created = time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)

const site shared.SiteCode = "WH1"

func unitID(n int) shared.UnitID {
	return shared.UnitID(fmt.Sprintf("0194f3c2-7b1a-7c3e-8a5d-%012x", n))
}

func inspectionID(n int) shared.InspectionID {
	return shared.InspectionID(fmt.Sprintf("0194f3c2-7b1a-7c3e-9a5d-%012x", n))
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

// aid builds a mobile aid type: no licence, no check.
func aid(t *testing.T, code string) *equipment.Type {
	t.Helper()
	ty, err := equipment.DefineType(created, equipment.TypeDefinition{Code: shared.TypeCode(code), Name: "Aid " + code, Class: equipment.ClassMobileAid})
	must(t, err)
	return ty
}

// truck builds a powered truck type with every optional field set.
func truck(t *testing.T, code string) *equipment.Type {
	t.Helper()
	ty, err := equipment.DefineType(created, equipment.TypeDefinition{
		Code: shared.TypeCode(code), Name: "Truck " + code, Class: equipment.ClassPoweredTruck,
		Capabilities: []shared.Capability{"access:lift-high", "hu:pallet"}, Limits: equipment.Limits{MaxLoadKg: 1600, MaxLiftHeightDm: 105, Positions: 2},
		Licence: "reach-truck", RequiresPreUseCheck: true, Checklist: equipment.Checklist{TemplateID: "pre-use-reach", Version: 2},
	})
	must(t, err)
	return ty
}

// unit registers unit n of the type at the site under the code.
func unit(t *testing.T, n int, at shared.SiteCode, code string, ty *equipment.Type) *equipment.Unit {
	t.Helper()
	u, err := equipment.RegisterUnit(created, unitID(n), at, shared.UnitCode(code), ty, false)
	must(t, err)
	return u
}

// template builds version v of the checklist id with two items.
func template(t *testing.T, id string, v int) *inspection.Template {
	t.Helper()
	tpl, err := inspection.Publish(created, inspection.TemplateDefinition{
		ID: shared.TemplateID(id), Version: v, Title: "Pre-use " + id,
		Items: []inspection.Item{{Code: "horn", Text: "Horn works", Required: true}, {Code: "mirror", Text: "Mirror is clean", AllowNotApplicable: true}},
	}, v > 1)
	must(t, err)
	return tpl
}

// record builds a PASS inspection of the unit made at the instant, as inspection n.
func record(t *testing.T, n int, unitN int, at time.Time) *inspection.PreUseInspection {
	t.Helper()
	i, err := inspection.Submit(inspection.Submission{
		ID: inspectionID(n), UnitID: unitID(unitN), Site: site, Template: template(t, "pre-use-reach", 1), Associate: "A-7",
		Answers: map[inspection.ItemCode]inspection.Answer{"horn": inspection.AnswerOK, "mirror": inspection.AnswerDefect}, At: at,
	})
	must(t, err)
	return i
}

func sessionID(n int) shared.SessionID {
	return shared.SessionID(fmt.Sprintf("0194f3c2-7b1a-7c3e-ba5d-%012x", n))
}

// signedOn signs the associate on to unit unitN (code "U-<unitN>", an aid at the site, never saved) at the instant,
// as session sessN, and returns the ACTIVE session with its events pulled.
func signedOn(t *testing.T, sessN, unitN int, who string, at time.Time) *session.Session {
	t.Helper()
	return signedOnAt(t, site, sessN, unitN, who, at)
}

func signedOnAt(t *testing.T, at shared.SiteCode, sessN, unitN int, who string, now time.Time) *session.Session {
	t.Helper()
	ty := aid(t, "cart")
	u, err := equipment.RegisterUnit(created, unitID(unitN), at, shared.UnitCode(fmt.Sprintf("U-%d", unitN)), ty, false)
	must(t, err)
	pol, err := policy.Default(at)
	must(t, err)
	s, _, err := session.SignOn(now, sessionID(sessN), session.SignOnFacts{Unit: u, Type: ty, Policy: pol, Associate: shared.AssociateID(who)})
	must(t, err)
	s.PullEvents()
	return s
}

// ended ends the session at the instant for the reason.
func ended(t *testing.T, s *session.Session, at time.Time, reason session.Reason) *session.Session {
	t.Helper()
	if did, err := s.End(at, reason); err != nil || !did {
		t.Fatalf("End = %v, %v", did, err)
	}
	s.PullEvents()
	return s
}
