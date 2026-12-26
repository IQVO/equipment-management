// Package errdesc describes an error for a log line or a span without the values a database error quotes.
package errdesc

import (
	"errors"
	"strings"
)

type sqlStater interface {
	error
	SQLState() string
}

// Of is err's text with the message of a Postgres error, which quotes row values, replaced by its SQLSTATE.
func Of(err error) string {
	if err == nil {
		return ""
	}
	// A joined error holds several failures, so each is described on its own.
	if joined, ok := err.(interface{ Unwrap() []error }); ok {
		text := err.Error()
		for _, e := range joined.Unwrap() {
			text = strings.ReplaceAll(text, e.Error(), Of(e))
		}
		return text
	}
	if wrapped := errors.Unwrap(err); wrapped != nil {
		return strings.ReplaceAll(err.Error(), wrapped.Error(), Of(wrapped))
	}
	if pg, ok := err.(sqlStater); ok {
		return "database error SQLSTATE " + pg.SQLState()
	}
	return err.Error()
}
