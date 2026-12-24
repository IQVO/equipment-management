package http

import (
	"errors"
	"fmt"
	"net"
	"net/http"
	"strings"

	"github.com/claudioed/equipment-management/internal/application/ports"
	"github.com/claudioed/equipment-management/internal/application/repository"
	"github.com/claudioed/equipment-management/internal/application/usecases"
	"github.com/claudioed/equipment-management/internal/domain/equipment"
	"github.com/claudioed/equipment-management/internal/domain/shared"
)

// problemBaseURI is the namespace of this service's RFC 7807 `type` URIs.
const problemBaseURI = "https://errors.equipment-management.warehouse-systems.dev/"

// problem is the fixed (status, slug, title) of one error category; the detail comes from the error at write time.
type problem struct {
	status     int
	slug       string
	title      string
	retryAfter string // the Retry-After header of a retryable 503
	detail     string // the fixed detail of a 5xx, which never echoes the cause
}

var internalProblem = problem{status: http.StatusInternalServerError, slug: "internal-error", title: "Internal server error", detail: "an unexpected error occurred"}

// retryable503 is a transient database refusal: a serialization failure (SQLSTATE 40001), a statement that waited out
// its timeout (57014), a connection that went away. The caller retries the same request.
var retryable503 = problem{
	status: http.StatusServiceUnavailable, slug: "temporarily-unavailable", title: "The request could not be completed right now; retry",
	retryAfter: "1", detail: "the database could not complete the request in time; retry the same request",
}

// Problems the adapter writes itself, before or instead of a use case.
var (
	idempotencyKeyRequired = problem{status: http.StatusBadRequest, slug: "idempotency-key-required", title: "Idempotency-Key header is required"}
	idempotencyKeyInvalid  = problem{status: http.StatusBadRequest, slug: "idempotency-key-invalid", title: "Idempotency-Key header is invalid"}
	idempotencyKeyReused   = problem{status: http.StatusConflict, slug: "idempotency-key-reused", title: "Idempotency-Key was already used with a different request"}
	notFoundResource       = problem{status: http.StatusNotFound, slug: "not-found", title: "Not found"}
	dependencyUnavailable  = problem{status: http.StatusServiceUnavailable, slug: "dependency-unavailable", title: "A runtime dependency is unavailable"}
	methodNotAllowed       = problem{status: http.StatusMethodNotAllowed, slug: "method-not-allowed", title: "Method not allowed"}
)

// catalogueEntry is one typed error, its problem and the replay class of that problem: what the Idempotency-Key
// middleware does with the answer (docs/idempotency-replay-classes.md).
type catalogueEntry struct {
	err    error
	p      problem
	replay replayClass
}

// Adapter-level errors that carry their own problem.
var (
	errUnknownQueryParameter = errors.New("unknown query parameter")
	errInvalidQuery          = errors.New("query parameter is invalid")
	errInvalidPathParameter  = errors.New("path parameter is invalid")
)

// requestCatalogue is the request itself. It is matched before the use cases' errors: a path parameter refused by the
// adapter wraps the domain error that explains why, and the 400 must win over that error's own 422. Every one is FINAL:
// the answer is a function of the request alone.
var requestCatalogue = []catalogueEntry{
	{errMalformedRequest, entry(400, "malformed-request-body", "Malformed request body"), replayFinal},
	{errUnknownQueryParameter, entry(400, "unknown-query-parameter", "Query parameter is not supported"), replayFinal},
	{errInvalidQuery, entry(400, "invalid-query-parameter", "Query parameter is invalid"), replayFinal},
	{errInvalidPathParameter, entry(400, "invalid-path-parameter", "Path parameter is invalid"), replayFinal},
	{errUnsupportedMediaType, entry(415, "unsupported-media-type", "The request body must be application/json"), replayFinal},
	{errBodyTooLarge, entry(413, "payload-too-large", "The request body is too large"), replayFinal},
}

func entry(status int, slug, title string) problem {
	return problem{status: status, slug: slug, title: title}
}

// applicationEntry is how this adapter answers one problem type of the use cases: its status and title, and the replay
// class it declares. The slug is the use cases' own (usecases.Describe of the representative error), never a second
// spelling, and TestTheDeclaredClassAgreesWithTheUseCases pins the class to theirs. One representative per slug is
// enough: the use cases decide which slug an error has.
type applicationEntry struct {
	representative error
	status         int
	title          string
	replay         replayClass
}

// applicationEntries are the problem types of the routes of types and units. The use cases answer more (the checklist,
// inspection, session, policy and licence slugs): the routes that can answer them arrive with the next REST change,
// which adds their entries here.
//
// FINAL: the answer is a function of the request and state that only moves one way (a code is held for ever, a class
// stays while a unit exists, a value is out of range). RETRYABLE: the answer depends on state a later request can change
// (a type or a unit defined later, a version moved, a status that moves back). When in doubt the class is RETRYABLE: a
// refusal that rolled everything back costs nothing to run again.
var applicationEntries = []applicationEntry{
	{usecases.ErrTypeAlreadyDefined, 409, "A type with that code is already defined", replayFinal},
	{usecases.ErrTypeNotFound, 404, "The equipment type is not defined", replayRetryable},
	{ports.ErrNotFound, 404, "Not found", replayRetryable},
	{repository.ErrConcurrentUpdate, 409, "The record was modified by another request; retry", replayRetryable},
	{equipment.ErrInvalidType, 422, "Type is invalid", replayFinal},
	{equipment.ErrInvalidCapabilities, 422, "Capabilities are invalid", replayFinal},
	{equipment.ErrInvalidLimits, 422, "Limits are invalid", replayFinal},
	{usecases.ErrUnknownTemplate, 422, "The checklist version the type pins is not published", replayFinal},
	{equipment.ErrTypeHasUnits, 409, "The class of a type with units cannot change", replayFinal},
	{equipment.ErrNoChange, 409, "The type already has that definition", replayRetryable},
	{repository.ErrUnitAlreadyRegistered, 409, "A unit with that site and code is already registered", replayFinal},
	{shared.ErrInvalidUnitCode, 422, "Unit is invalid", replayFinal},
	{equipment.ErrInvalidReason, 422, "The out-of-service reason is not one a person may name", replayFinal},
	{equipment.ErrAlreadyOutOfService, 409, "The unit is already out of service", replayRetryable},
	{equipment.ErrNotOutOfService, 409, "The unit is not out of service", replayRetryable},
	{equipment.ErrIllegalTransition, 409, "The unit's status does not allow this command", replayRetryable},
	{usecases.ErrInvalidQuery, 400, "Limit, cursor or filter is invalid", replayFinal},
}

// applicationBySlug indexes the use cases' entries by their slug.
var applicationBySlug = map[string]catalogueEntry{}

// problemCatalogue is every problem type this adapter answers on a route, in match order: the request first, then the
// use cases'. Every entry declares its replay class; an entry without one fails TestEveryCatalogueEntryDeclaresAReplayClass.
var problemCatalogue = buildCatalogue()

func buildCatalogue() []catalogueEntry {
	out := append([]catalogueEntry(nil), requestCatalogue...)
	for _, a := range applicationEntries {
		p, ok := usecases.Describe(a.representative)
		if !ok {
			panic(fmt.Sprintf("http: the use cases do not know the error %q", a.representative))
		}
		e := catalogueEntry{err: a.representative, p: entry(a.status, p.Slug, a.title), replay: a.replay}
		applicationBySlug[p.Slug] = e
		out = append(out, e)
	}
	return out
}

// sqlStater is what a Postgres error exposes; the adapter reads the code without importing a driver.
type sqlStater interface{ SQLState() string }

// transient reports whether err says the database could not do the work now but may a moment later, anywhere in its
// chain: a serialization failure (40001), a statement timeout (57014), a connection exception (class 08), a server
// shutting down or not accepting connections (57P01, 57P02, 57P03), too many connections (53300), or a network error
// (the dial of a connect error, a reset connection, a deadline). The same request, sent again, is safe: nothing was
// committed.
func transient(err error) bool {
	var s sqlStater
	if errors.As(err, &s) {
		code := s.SQLState()
		switch code {
		case "40001", "57014", "57P01", "57P02", "57P03", "53300":
			return true
		}
		return strings.HasPrefix(code, "08")
	}
	var network net.Error
	return errors.As(err, &network)
}

// entryFor returns the catalogue entry err matches: the request's refusals first, then the use cases' problem of the
// error (their match order decides between two sentinels an error carries).
func entryFor(err error) (catalogueEntry, bool) {
	for _, e := range requestCatalogue {
		if errors.Is(err, e.err) {
			return e, true
		}
	}
	if p, ok := usecases.Describe(err); ok {
		e, known := applicationBySlug[p.Slug]
		return e, known
	}
	return catalogueEntry{}, false
}

// problemFor returns the problem of the entry err matches, the retryable 503 of a transient database error, or the
// internal-error problem.
func problemFor(err error) problem {
	if e, ok := entryFor(err); ok {
		return e.p
	}
	if transient(err) {
		return retryable503
	}
	return internalProblem
}

// replayOf returns the replay class of the entry err matches; replayUnset for an error the catalogue does not know (a
// 5xx, never stored).
func replayOf(err error) replayClass {
	e, _ := entryFor(err)
	return e.replay
}
