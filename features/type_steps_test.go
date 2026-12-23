package features_test

import (
	"fmt"
	"strings"

	"github.com/cucumber/godog"

	"github.com/claudioed/equipment-management/internal/domain/equipment"
	"github.com/claudioed/equipment-management/internal/domain/shared"
)

// typeDef builds a definition for the scenario. A type that requires a check pins a checklist.
func typeDef(code, class string, check bool, licence string) equipment.TypeDefinition {
	def := equipment.TypeDefinition{
		Code: shared.TypeCode(code), Name: code, Class: equipment.Class(class), RequiresPreUseCheck: check, Licence: shared.QualificationName(licence),
	}
	if check {
		def.Checklist = equipment.Checklist{TemplateID: "pre-use", Version: 1}
	}
	return def
}

func (w *world) define(def equipment.TypeDefinition) error {
	ty, err := equipment.DefineType(w.tick(), def)
	if err == nil {
		w.ty = ty
		w.types[string(def.Code)] = ty
	}
	return w.answer(err)
}

func distinctGrants(n int) []shared.Capability {
	out := make([]shared.Capability, n)
	for i := range out {
		out[i] = shared.Capability(fmt.Sprintf("hu:unit-%c", 'a'+i))
	}
	return out
}

func registerTypeSteps(sc *godog.ScenarioContext, w *world) {
	sc.Step(`^I define the type "([^"]*)" of class "([^"]*)" with pre-use check "(true|false)" and licence "([^"]*)"$`,
		func(code, class, check, licence string) error {
			return w.define(typeDef(code, class, check == "true", licence))
		})
	sc.Step(`^I define the type "([^"]*)" of class "([^"]*)" with pre-use check "(true|false)" and licence "([^"]*)" granting "([^"]*)"$`,
		func(code, class, check, licence, grant string) error {
			def := typeDef(code, class, check == "true", licence)
			def.Capabilities = []shared.Capability{shared.Capability(grant)}
			return w.define(def)
		})
	sc.Step(`^I define the type "([^"]*)" of class "([^"]*)" with pre-use check "(true|false)" and licence "([^"]*)" granting "([^"]*)" and "([^"]*)"$`,
		func(code, class, check, licence, a, b string) error {
			def := typeDef(code, class, check == "true", licence)
			def.Capabilities = []shared.Capability{shared.Capability(a), shared.Capability(b)}
			return w.define(def)
		})
	sc.Step(`^I define the type "([^"]*)" of class "([^"]*)" with pre-use check "(true|false)" and licence "([^"]*)" granting (\d+) distinct capabilities$`,
		func(code, class, check, licence string, n int) error {
			def := typeDef(code, class, check == "true", licence)
			def.Capabilities = distinctGrants(n)
			return w.define(def)
		})
	sc.Step(`^I define the type "([^"]*)" of class "([^"]*)" with pre-use check "(true|false)" and licence "([^"]*)" and a load limit of (\d+) kg$`,
		func(code, class, check, licence string, kg int) error {
			def := typeDef(code, class, check == "true", licence)
			def.Limits = equipment.Limits{MaxLoadKg: kg}
			return w.define(def)
		})
	sc.Step(`^the type "([^"]*)" of class "([^"]*)" with no check and no licence is defined$`, func(code, class string) error {
		return w.define(typeDef(code, class, false, ""))
	})
	sc.Step(`^the type "([^"]*)" of class "([^"]*)" with a pre-use check and the licence "([^"]*)" is defined$`, func(code, class, licence string) error {
		return w.define(typeDef(code, class, true, licence))
	})
	registerRedefineSteps(sc, w)
	registerTypeOutcomes(sc, w)
}

func registerRedefineSteps(sc *godog.ScenarioContext, w *world) {
	sc.Step(`^I rename the type to "([^"]*)"$`, func(name string) error {
		def := w.ty.Definition()
		def.Name = name
		return w.answer(w.ty.Redefine(w.tick(), def, false))
	})
	sc.Step(`^I redefine the type exactly as it is$`, func() error {
		return w.answer(w.ty.Redefine(w.tick(), w.ty.Definition(), false))
	})
	sc.Step(`^I redefine the type as class "([^"]*)" while it has (units|no units)$`, func(class, units string) error {
		def := w.ty.Definition()
		def.Class = equipment.Class(class)
		return w.answer(w.ty.Redefine(w.tick(), def, units == "units"))
	})
}

func registerTypeOutcomes(sc *godog.ScenarioContext, w *world) {
	sc.Step(`^the type is defined at version (\d+)$`, func(version int) error {
		if w.err != nil || w.ty == nil || int(w.ty.Version()) != version {
			return fmt.Errorf("the type was not defined at version %d: %v", version, w.err)
		}
		return nil
	})
	sc.Step(`^the type is at version (\d+)$`, func(version int) error {
		if int(w.ty.Version()) != version {
			return fmt.Errorf("the type is at version %d, want %d", w.ty.Version(), version)
		}
		return nil
	})
	sc.Step(`^the type grants exactly "([^"]*)"$`, func(list string) error {
		var got []string
		for _, c := range w.ty.Capabilities() {
			got = append(got, c.String())
		}
		if joined := strings.Join(got, ", "); joined != list {
			return fmt.Errorf("the type grants %q, want %q", joined, list)
		}
		return nil
	})
}
