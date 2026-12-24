package http

import (
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"sort"
	"strconv"

	"github.com/go-chi/chi/v5"

	"github.com/claudioed/equipment-management/internal/domain/shared"
)

func errUnknownQuery(name string) error {
	return fmt.Errorf("%w: %q is not a parameter of this operation", errUnknownQueryParameter, name)
}

func invalidQuery(name, why string) error {
	return fmt.Errorf("%w: %s %s", errInvalidQuery, name, why)
}

func invalidPath(name string, cause error) error {
	return fmt.Errorf("%w: %s: %w", errInvalidPathParameter, name, cause)
}

// pathParam returns the DECODED value of a path parameter. chi routes on the request's RawPath when it has one
// (lower-case hex in an escape, an escaped slash) and then hands a handler the raw, still-escaped segment; a request
// without RawPath carries it decoded already. Every spelling of an escape (%c3%a9, %C3%A9, the letters themselves) must
// name one value, and the rule that follows applies to that value, so a control character cannot pass as its own
// escape text.
func pathParam(r *http.Request, name string) (string, error) {
	raw := chi.URLParam(r, name)
	if r.URL.RawPath == "" {
		return raw, nil
	}
	v, err := url.PathUnescape(raw)
	if err != nil {
		return "", invalidPath(name, errors.New("is not valid percent-encoding"))
	}
	return v, nil
}

// pathSite reads {site} and validates it with the domain rule: a canonical site code (no surrounding whitespace, no
// control character, valid UTF-8, at most 64 bytes), applied to the decoded value. A value the constructor would trim
// is refused, not trimmed: one site must not have two spellings. It runs before any use case, so a NUL byte or
// invalid UTF-8 never reaches a Postgres text parameter.
func pathSite(r *http.Request) (string, error) {
	raw, err := pathParam(r, "site")
	if err != nil {
		return "", err
	}
	site, err := shared.NewSiteCode(raw)
	if err != nil || site.String() != raw {
		return "", invalidPath("site", errors.Join(shared.ErrInvalidSiteCode, err))
	}
	return raw, nil
}

// pathUnitCode reads {code} of a unit and validates it as a unit code.
func pathUnitCode(r *http.Request) (string, error) {
	raw, err := pathParam(r, "code")
	if err != nil {
		return "", err
	}
	if _, err := shared.NewUnitCode(raw); err != nil {
		return "", invalidPath("code", err)
	}
	return raw, nil
}

// pathTypeCode reads {code} of a type and validates it as a type code.
func pathTypeCode(r *http.Request) (string, error) {
	raw, err := pathParam(r, "code")
	if err != nil {
		return "", err
	}
	if _, err := shared.NewTypeCode(raw); err != nil {
		return "", invalidPath("code", err)
	}
	return raw, nil
}

// pathTemplateID reads {template_id} and validates it as a checklist id.
func pathTemplateID(r *http.Request) (string, error) {
	raw, err := pathParam(r, "template_id")
	if err != nil {
		return "", err
	}
	if _, err := shared.NewTemplateID(raw); err != nil {
		return "", invalidPath("template_id", err)
	}
	return raw, nil
}

// pathTemplateVersion reads {version} of a checklist: a whole number from 1 to 2147483647 written in digits only, so one
// version has one spelling. Anything else names no version and is a refusal of the path, not a version that is missing.
func pathTemplateVersion(r *http.Request) (int, error) {
	raw, err := pathParam(r, "version")
	if err != nil {
		return 0, err
	}
	n, perr := strconv.ParseUint(raw, 10, 31)
	if perr != nil || n < 1 || raw[0] == '0' {
		return 0, invalidPath("version", errors.New("must be a whole number from 1 to 2147483647"))
	}
	return int(n), nil
}

// pageQuery reads the limit and the cursor of a list; a parameter that is neither of them nor one of others is refused.
func pageQuery(r *http.Request, others ...string) (cursor string, limit int, err error) {
	if name := unknownParam(r, append([]string{"limit", "cursor"}, others...)...); name != "" {
		return "", 0, errUnknownQuery(name)
	}
	if cursor, err = singleQuery(r, "cursor"); err != nil {
		return "", 0, err
	}
	limit, err = queryLimit(r)
	return cursor, limit, err
}

// rejectBadQuery answers 400 for a query string that does not parse (a bad percent escape): net/url would otherwise
// drop the pair silently and the request would be read as if the parameter were absent.
func rejectBadQuery(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if _, err := url.ParseQuery(r.URL.RawQuery); err != nil {
			writeError(w, r, invalidQuery("query string", "is not valid percent-encoding"))
			return
		}
		next.ServeHTTP(w, r)
	})
}

// unknownParam returns the first query parameter of r (sorted) not in allowed, or "".
func unknownParam(r *http.Request, allowed ...string) string {
	known := map[string]bool{}
	for _, a := range allowed {
		known[a] = true
	}
	var names []string
	for name := range r.URL.Query() {
		if !known[name] {
			names = append(names, name)
		}
	}
	if len(names) == 0 {
		return ""
	}
	sort.Strings(names)
	return names[0]
}

// singleQuery returns the one value of a query parameter ("" when absent) and fails when it is repeated.
func singleQuery(r *http.Request, name string) (string, error) {
	vals := r.URL.Query()[name]
	if len(vals) > 1 {
		return "", invalidQuery(name, "must not be repeated")
	}
	if len(vals) == 0 {
		return "", nil
	}
	return vals[0], nil
}

// filterQuery reads an optional filter: absent is "", but a filter that is named has a value, so `?class=` is a refusal
// and not "no filter".
func filterQuery(r *http.Request, name string) (string, error) {
	v, err := singleQuery(r, name)
	if err != nil {
		return "", err
	}
	if _, named := r.URL.Query()[name]; named && v == "" {
		return "", invalidQuery(name, "must not be empty")
	}
	return v, nil
}

// queryTypeCode reads an optional type code filter. A value that is no type code is refused here: the use case would
// answer it as a type that is invalid, which is the wrong word for a filter.
func queryTypeCode(r *http.Request, name string) (string, error) {
	raw, err := filterQuery(r, name)
	if err != nil || raw == "" {
		return "", err
	}
	if _, perr := shared.NewTypeCode(raw); perr != nil {
		return "", invalidQuery(name, "must be a type code")
	}
	return raw, nil
}

// queryLimit parses the optional limit: 0 (the use case's default) when absent, else an integer; its range is the use
// case's. A limit written 0 is not "absent": it is handed on as -1, which the use case refuses, so a caller who asked
// for an empty page gets a refusal, not the default page.
func queryLimit(r *http.Request) (int, error) {
	raw, err := singleQuery(r, "limit")
	if err != nil {
		return 0, err
	}
	if _, present := r.URL.Query()["limit"]; !present {
		return 0, nil
	}
	n, perr := strconv.Atoi(raw)
	if perr != nil {
		return 0, invalidQuery("limit", "must be an integer")
	}
	if n == 0 {
		return -1, nil
	}
	return n, nil
}
