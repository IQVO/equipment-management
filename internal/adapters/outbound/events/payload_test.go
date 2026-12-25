package events_test

import (
	"context"
	"encoding/json"
	"reflect"
	"testing"

	"github.com/claudioed/equipment-management/internal/adapters/outbound/events"
)

// dataOf encodes the named event and returns its envelope and its data as plain maps.
func dataOf(t *testing.T, s *scenario, name string) (env, data map[string]any) {
	t.Helper()
	m, err := encoderWithID(goldenIDs[name]).Encode(context.Background(), s.get(name))
	check(t, err)
	env = map[string]any{}
	check(t, json.Unmarshal(m.Value, &env))
	return env, env["data"].(map[string]any)
}

// Optional fields are omitted when absent, never written as null or as an empty value, so a field a consumer does
// not know yet is no new key for it.
func TestOptionalFieldsAreOmittedWhenAbsent(t *testing.T) {
	s := newScenario(t)
	for _, c := range []struct {
		event   string
		absent  []string
		present []string
	}{
		{"type_defined_minimal", []string{"licence_qualification", "checklist_template_id", "checklist_template_version", "limits"}, []string{"type_code", "name", "class", "capabilities", "requires_pre_use_check", "version"}},
		{"type_defined", nil, []string{"licence_qualification", "checklist_template_id", "checklist_template_version", "limits"}},
		{"signed_on_without_station", []string{"station_id"}, []string{"session_id", "associate_id", "capabilities", "started_at"}},
		{"signed_on", nil, []string{"station_id"}},
		{"signed_off_unit_out_of_service", []string{"station_id"}, []string{"reason_code", "unit_status", "ended_at"}},
		{"availability_changed_in_use", []string{"reason_code"}, []string{"status", "previous_status"}},
		{"availability_changed_available", []string{"reason_code"}, []string{"status", "previous_status"}},
		{"availability_changed_out_of_service", nil, []string{"reason_code"}},
		{"inspection_pass", []string{"failed_item_codes"}, []string{"valid_until", "template_id", "template_version"}},
		{"inspection_fail", []string{"valid_until"}, []string{"failed_item_codes"}},
	} {
		_, data := dataOf(t, s, c.event)
		for _, k := range c.absent {
			if v, has := data[k]; has {
				t.Errorf("%s carries %s = %v, want it omitted", c.event, k, v)
			}
		}
		for _, k := range c.present {
			if _, has := data[k]; !has {
				t.Errorf("%s misses %s", c.event, k)
			}
		}
	}
}

// The limits of a type use metres for the lift height, and carry only the limits that are set.
func TestTypeLimitsAreOnlyThoseSetAndTheLiftHeightIsInMetres(t *testing.T) {
	s := newScenario(t)
	_, data := dataOf(t, s, "type_defined")
	want := map[string]any{"max_load_kg": float64(1600), "max_lift_height_m": 9.5, "positions": float64(2)}
	if got := data["limits"]; !reflect.DeepEqual(got, want) {
		t.Fatalf("limits = %v, want %v", got, want)
	}
	if got, want := data["capabilities"], []any{"access:lift-high", "equip:reach-truck", "hu:pallet"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("capabilities = %v, want %v (sorted, with the type's own)", got, want)
	}
}

// The snapshot of the limits on a sign-on carries positions and the rated load, and only those that are set.
func TestSignedOnCarriesTheLimitsSnapshot(t *testing.T) {
	s := newScenario(t)
	_, data := dataOf(t, s, "signed_on")
	want := map[string]any{"positions": float64(2), "max_load_kg": float64(1600)}
	if got := data["limits"]; !reflect.DeepEqual(got, want) {
		t.Fatalf("limits = %v, want %v", got, want)
	}
}

// The ordering contract: every event about a unit is keyed by the unit id, carries the unit's version and its status
// after the command, and the events of ONE command carry the SAME version and the same final status.
func TestEventsOfOneCommandCarryTheSameVersionAndStatus(t *testing.T) {
	s := newScenario(t)
	multi := 0
	for _, evs := range s.commands {
		if len(evs) < 2 {
			continue
		}
		multi++
		var versions, statuses, keys, subjects []any
		for _, ev := range evs {
			m, err := events.Encoder{}.Encode(context.Background(), ev)
			check(t, err)
			var env map[string]any
			check(t, json.Unmarshal(m.Value, &env))
			data := env["data"].(map[string]any)
			status := data["unit_status"]
			if status == nil {
				status = data["status"]
			}
			versions, statuses = append(versions, data["version"]), append(statuses, status)
			keys, subjects = append(keys, string(m.Key)), append(subjects, env["subject"])
			if string(m.Key) != data["unit_id"] || env["subject"] != data["unit_id"] {
				t.Errorf("%s: key %q and subject %v are not the unit id %v", ev.EventName(), m.Key, env["subject"], data["unit_id"])
			}
		}
		for i := 1; i < len(evs); i++ {
			if versions[i] != versions[0] || statuses[i] != statuses[0] || keys[i] != keys[0] || subjects[i] != subjects[0] {
				t.Errorf("the events of one command differ: versions %v statuses %v keys %v", versions, statuses, keys)
			}
		}
	}
	if multi < 4 {
		t.Fatalf("only %d commands raised several events: the scenario must show sign-on, sign-off, defect and a failed inspection", multi)
	}
}

// A sign-on is the SignedOn event first and the unit's change after it, as the order of the use case says.
func TestSignOnRaisesSignedOnThenAvailabilityChanged(t *testing.T) {
	s := newScenario(t)
	_, on := dataOf(t, s, "signed_on")
	_, changed := dataOf(t, s, "availability_changed_in_use")
	if on["unit_status"] != "IN_USE" || changed["status"] != "IN_USE" || changed["previous_status"] != "AVAILABLE" {
		t.Fatalf("sign-on %v, change %v", on, changed)
	}
	if on["version"] != changed["version"] {
		t.Fatalf("versions %v and %v differ", on["version"], changed["version"])
	}
	_, off := dataOf(t, s, "signed_off")
	_, back := dataOf(t, s, "availability_changed_available")
	if off["reason_code"] != "OPERATOR" || off["unit_status"] != "AVAILABLE" || back["status"] != "AVAILABLE" || back["previous_status"] != "IN_USE" {
		t.Fatalf("sign-off %v, change %v", off, back)
	}
	if off["version"] != back["version"] || off["version"].(float64) <= on["version"].(float64) {
		t.Fatalf("versions: on %v, off %v, back %v", on["version"], off["version"], back["version"])
	}
}

// An associate and a station are opaque ids: nothing a person could be named by travels in an event.
func TestNoEventCarriesAKeyThatLooksLikeAPerson(t *testing.T) {
	s := newScenario(t)
	for _, n := range s.events {
		_, data := dataOf(t, s, n.name)
		for k := range data {
			switch k {
			case "name":
				if n.name != "type_defined" && n.name != "type_defined_minimal" {
					t.Errorf("%s carries %q", n.name, k)
				}
			case "first_name", "last_name", "full_name", "email", "phone", "photo", "note", "comment", "text":
				t.Errorf("%s carries %q", n.name, k)
			}
		}
	}
}
