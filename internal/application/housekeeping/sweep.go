package housekeeping

import (
	"context"
	"errors"
	"log/slog"
	"time"

	"github.com/claudioed/equipment-management/internal/application/errdesc"
	"github.com/claudioed/equipment-management/internal/application/views"
)

// SessionService is what the session sweep needs of the use cases.
type SessionService interface {
	// SweepSessions ends the sessions past their site's cap; limit 0 is the use case's default (100).
	SweepSessions(ctx context.Context, limit int) (views.SweepView, error)
	// CountActiveSessions counts the ACTIVE sessions of every site.
	CountActiveSessions(ctx context.Context) (int, error)
}

// SweepObserver is told what each pass did: how many sessions it ended and failed to end, and how many sessions are
// active after it (the gauge). A count that could not be read is not reported: the gauge keeps its last value.
type SweepObserver interface {
	SessionsSwept(ended, failed int)
	ActiveSessions(n int)
}

// SessionSweeper ends the sessions that outlived their site's cap on a timer: a forgotten sign-off would otherwise
// hold its unit for ever (one associate per unit). Every replica may run it: each candidate is ended in a unit of work
// that re-checks it under the locks, so a second replica finds it ended and does nothing.
type SessionSweeper struct {
	Service  SessionService
	Observer SweepObserver // nil observes nothing
	Logger   *slog.Logger  // nil logs through slog's default
}

// NewSessionSweeper returns a sweeper over the use cases.
func NewSessionSweeper(svc SessionService, observer SweepObserver) *SessionSweeper {
	return &SessionSweeper{Service: svc, Observer: observer}
}

// Pass runs one pass and returns what it ended. A candidate that failed does not hide those that ended: the counts
// are reported and the errors come back joined with that of the count, if it failed.
func (s *SessionSweeper) Pass(ctx context.Context) (views.SweepView, error) {
	out, sweepErr := s.Service.SweepSessions(ctx, 0)
	if s.Observer != nil {
		s.Observer.SessionsSwept(out.Ended, out.Failed)
	}
	active, countErr := s.Service.CountActiveSessions(ctx)
	if countErr == nil && s.Observer != nil {
		s.Observer.ActiveSessions(active)
	}
	return out, errors.Join(sweepErr, countErr)
}

// Run passes at once and then every interval until ctx is cancelled. It returns only after a pass in flight has
// finished, so the caller can close the connection pool right after it. A failed pass is logged and the loop goes on.
func (s *SessionSweeper) Run(ctx context.Context, interval time.Duration) {
	runEvery(ctx, interval, s.logPass)
}

func (s *SessionSweeper) logPass(ctx context.Context) {
	logger := s.Logger
	if logger == nil {
		logger = slog.Default()
	}
	out, err := s.Pass(ctx)
	switch {
	case err != nil && ctx.Err() == nil:
		logger.WarnContext(ctx, "session sweep failed", "ended", out.Ended, "failed", out.Failed, "error", errdesc.Of(err))
	case out.Ended > 0:
		logger.InfoContext(ctx, "session sweep", "ended", out.Ended)
	}
}
