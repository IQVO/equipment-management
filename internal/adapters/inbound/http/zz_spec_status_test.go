package http_test

import (
	"sort"
	"testing"
)

// This file sorts last in the package on purpose: Go runs the tests of a package in file-name order, and this one reads
// what every test before it made the router answer.

// Every status the router answered for a route, in any test of the package, is declared in apis/openapi.yaml for that
// operation: a returned status the operation does not declare is a spec that lies. What the router answers before a
// route is chosen (an unknown path, a NUL in the path, a wrong method) has no operation and is declared by each
// operation's default response.
func TestEveryStatusTheRouterAnsweredIsDeclaredForItsOperation(t *testing.T) {
	declared := map[string]map[string]any{} // "METHOD route" -> responses
	for _, op := range loadSpec(t) {
		declared[op.Method+" "+op.Path] = op.Responses
	}
	seenMu.Lock()
	defer seenMu.Unlock()
	var undeclared []string
	checked := 0
	for key := range seen {
		method, route, status := key[0], key[1], key[2]
		if route == "unmatched" || route == "" {
			continue
		}
		responses, ok := declared[method+" "+route]
		if !ok {
			undeclared = append(undeclared, method+" "+route+" is not an operation of the spec")
			continue
		}
		checked++
		if _, declared := responses[status]; !declared {
			undeclared = append(undeclared, method+" "+route+" answered "+status+", declared: "+declaredList(responses))
		}
	}
	sort.Strings(undeclared)
	for _, u := range undeclared {
		t.Error(u)
	}
	if checked < 30 {
		t.Errorf("only %d (operation, status) pairs were observed; the tests before this one should have produced many more", checked)
	}
}
