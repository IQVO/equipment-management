package http_test

import (
	"os"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"

	inboundhttp "github.com/claudioed/equipment-management/internal/adapters/inbound/http"
	"github.com/claudioed/equipment-management/internal/domain/shared"
	"github.com/claudioed/equipment-management/internal/testing/capabilitycases"
)

const specPath = "../../../../apis/openapi.yaml"

// specOperation is one operation of the spec.
type specOperation struct {
	Method, Path, ID string
	HasBody          bool
	Responses        map[string]any
}

var httpMethods = map[string]bool{"get": true, "put": true, "post": true, "delete": true, "patch": true, "head": true, "options": true}

// loadSpec reads every operation of apis/openapi.yaml; the parameters a path item shares are not operations.
func loadSpec(t *testing.T) []specOperation {
	t.Helper()
	raw, err := os.ReadFile(specPath)
	if err != nil {
		t.Fatal(err)
	}
	var doc struct {
		Paths map[string]map[string]any `yaml:"paths"`
	}
	if err := yaml.Unmarshal(raw, &doc); err != nil {
		t.Fatal(err)
	}
	var out []specOperation
	for path, item := range doc.Paths {
		for method, v := range item {
			if !httpMethods[method] {
				continue
			}
			op, _ := v.(map[string]any)
			id, _ := op["operationId"].(string)
			responses, _ := op["responses"].(map[string]any)
			_, hasBody := op["requestBody"]
			out = append(out, specOperation{Method: strings.ToUpper(method), Path: path, ID: id, HasBody: hasBody, Responses: responses})
		}
	}
	return out
}

// Every operation of the spec has a route and every route has an operation: same method, same path and the same
// operationId.
func TestRoutesAndSpecAgree(t *testing.T) {
	spec := map[string]string{} // "METHOD /path" -> operationId
	for _, op := range loadSpec(t) {
		spec[op.Method+" "+op.Path] = op.ID
	}
	code := map[string]string{}
	for _, op := range inboundhttp.Operations() {
		code[op.Method+" "+op.Pattern] = op.ID
	}
	if keys(spec) != keys(code) {
		t.Fatalf("spec and router disagree:\nspec:   %s\nrouter: %s", keys(spec), keys(code))
	}
	for k, id := range spec {
		if id == "" || code[k] != id {
			t.Errorf("%s: spec operationId %q, router %q", k, id, code[k])
		}
	}
}

func keys(m map[string]string) string {
	var out []string
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return strings.Join(out, "\n        ")
}

// Every slug of the catalogue is documented in the spec text of the responses that can answer it, and so is every
// problem the middleware and the probes answer.
func TestEveryProblemSlugIsNamedInTheSpec(t *testing.T) {
	raw, err := os.ReadFile(specPath)
	if err != nil {
		t.Fatal(err)
	}
	text := string(raw)
	for _, e := range inboundhttp.Catalogue() {
		if !strings.Contains(text, "`"+e.Slug+"`") {
			t.Errorf("the spec never names the problem type %q", e.Slug)
		}
	}
	for _, slug := range []string{"idempotency-key-required", "idempotency-key-invalid", "idempotency-key-reused", "temporarily-unavailable", "internal-error", "dependency-unavailable", "method-not-allowed"} {
		if !strings.Contains(text, "`"+slug+"`") {
			t.Errorf("the spec never names the problem type %q", slug)
		}
	}
}

// The catalogue gives every entry a class, and 4xx statuses only; a slug appears twice only with the same status and
// class.
func TestEveryCatalogueEntryDeclaresAReplayClass(t *testing.T) {
	seen := map[string]inboundhttp.CatalogueEntry{}
	for _, e := range inboundhttp.Catalogue() {
		if e.Class != "FINAL" && e.Class != "OUTCOME" && e.Class != "RETRYABLE" {
			t.Errorf("%s has class %q", e.Slug, e.Class)
		}
		if prev, dup := seen[e.Slug]; dup {
			t.Errorf("slug %q appears twice (%d %s and %d %s)", e.Slug, prev.Status, prev.Class, e.Status, e.Class)
		}
		seen[e.Slug] = e
		if e.Status < 400 || e.Status >= 500 {
			t.Errorf("%s has status %d", e.Slug, e.Status)
		}
	}
}

// This file sorts after the others that drive routes: Go runs the tests of a package in file-name order, and the next
// test reads what every test before it made the router answer. (zz_spec_status_test.go holds it.)

func declaredList(m map[string]any) string {
	var out []string
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return strings.Join(out, ",")
}

// An operation that takes a body declares the two refusals of the body, and one that takes none does not.
func TestOperationsWithABodyDeclare413And415(t *testing.T) {
	withBody := 0
	for _, op := range loadSpec(t) {
		_, has413 := op.Responses[strconv.Itoa(413)]
		_, has415 := op.Responses[strconv.Itoa(415)]
		if op.HasBody != (has413 && has415) || (!op.HasBody && (has413 || has415)) {
			t.Errorf("%s %s (%s): requestBody=%v 413=%v 415=%v", op.Method, op.Path, op.ID, op.HasBody, has413, has415)
		}
		if op.HasBody {
			withBody++
		}
	}
	// define a type, redefine a type, register a unit, take a unit out of service, publish a checklist version, submit an
	// inspection, sign on, sign off (its body is optional) and replace a site's policy
	if withBody != 9 {
		t.Errorf("%d operations take a body, want 9", withBody)
	}
}

// The capability pattern of the REST spec accepts and refuses what the domain grammar accepts and refuses.
func TestTheOpenAPICapabilityPatternIsTheDomainGrammar(t *testing.T) {
	raw, err := os.ReadFile(specPath)
	if err != nil {
		t.Fatal(err)
	}
	var doc struct {
		Components struct {
			Schemas map[string]struct {
				Pattern string `yaml:"pattern"`
			} `yaml:"schemas"`
		} `yaml:"components"`
	}
	if err := yaml.Unmarshal(raw, &doc); err != nil {
		t.Fatal(err)
	}
	re, err := regexp.Compile(doc.Components.Schemas["Capability"].Pattern)
	if err != nil || re.String() == "" {
		t.Fatalf("the Capability schema has no usable pattern: %q, %v", re, err)
	}
	for _, grant := range append(capabilitycases.Accepted(), capabilitycases.Refused()...) {
		_, domainErr := shared.NewCapability(grant)
		if got := re.MatchString(grant); got != (domainErr == nil) {
			t.Errorf("capability %q: the spec pattern accepts it = %v, the domain accepts it = %v", grant, got, domainErr == nil)
		}
	}
}
