package mcp

import (
	"context"
	"fmt"
	"log/slog"
	"strings"
	"unicode"

	"github.com/claudioed/equipment-management/internal/application/errdesc"
	"github.com/claudioed/equipment-management/internal/application/usecases"
)

// toolErr is a tool error the model reads as "<slug>: <detail>"; the detail may echo its input.
type toolErr struct{ slug, detail string }

func (e toolErr) Error() string { return fmt.Sprintf("%s: %s", e.slug, e.detail) }

func toolError(slug, detail string) error { return toolErr{slug: slug, detail: detail} }

// mapError is the slug of the REST catalogue (usecases.Describe, the same table the HTTP adapter answers from) with the
// use case's own text as the detail. An error the catalogue does not know is not the request's fault: the model reads
// the generic internal-error and the log gets the error without the values a database quotes.
func mapError(ctx context.Context, err error) error {
	if p, ok := usecases.Describe(err); ok {
		return toolError(p.Slug, err.Error())
	}
	slog.ErrorContext(ctx, "mcp tool failed with an unexpected error", "error", oneLine(errdesc.Of(err)))
	return toolError("internal-error", "an unexpected internal error occurred")
}

// oneLine replaces every control character (a line break the request put in its text) with a space, so a log line
// stays one line whatever the sink does with it.
func oneLine(s string) string {
	s = strings.NewReplacer("\n", " ", "\r", " ").Replace(s)
	return strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return ' '
		}
		return r
	}, s)
}
