package main

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	inboundhttp "github.com/claudioed/equipment-management/internal/adapters/inbound/http"
	"github.com/claudioed/equipment-management/internal/adapters/outbound/postgres"
	"github.com/claudioed/equipment-management/internal/adapters/outbound/system"
	"github.com/claudioed/equipment-management/internal/adapters/outbound/telemetry"
	"github.com/claudioed/equipment-management/internal/application/housekeeping"
	"github.com/claudioed/equipment-management/internal/application/ports"
	"github.com/claudioed/equipment-management/internal/application/usecases"
)

// Limits of the HTTP server. The header and body reads are bounded in time, an idle keep-alive connection is closed,
// and the header block has a size limit; the body has its own (64 KiB, in the adapter).
const (
	readHeaderTimeout = 5 * time.Second
	readTimeout       = 30 * time.Second
	idleTimeout       = 120 * time.Second
	maxHeaderBytes    = 64 << 10
)

// newHTTPServer is the server every request goes through, with the limits above.
func newHTTPServer(handler http.Handler) *http.Server {
	return &http.Server{
		Handler: handler, ReadHeaderTimeout: readHeaderTimeout, ReadTimeout: readTimeout, IdleTimeout: idleTimeout, MaxHeaderBytes: maxHeaderBytes,
	}
}

// startLoop runs run in the background and returns the func that stops it: it cancels the loop and waits for the pass
// in flight, so the pool can be closed right after. The loop outlives the context that starts the stop of the process,
// which only the returned func ends.
func startLoop(ctx context.Context, run func(ctx context.Context)) (stop func()) {
	loopCtx, cancel := context.WithCancel(context.WithoutCancel(ctx))
	done := make(chan struct{})
	go func() {
		defer close(done)
		run(loopCtx)
	}()
	return func() {
		cancel()
		<-done
	}
}

// startPurger runs the idempotency purge in the background; stop ends it after the pass in flight.
func startPurger(ctx context.Context, p *housekeeping.IdempotencyPurger, interval time.Duration) (stop func()) {
	return startLoop(ctx, func(ctx context.Context) { p.Run(ctx, interval) })
}

// startSweeper runs the session sweep in the background; stop ends it after the pass in flight.
func startSweeper(ctx context.Context, s *housekeeping.SessionSweeper, interval time.Duration) (stop func()) {
	return startLoop(ctx, func(ctx context.Context) { s.Run(ctx, interval) })
}

// stopBackgroundThenClosePool is the tail of the exit order: the loops that use the pool stop (and finish what they
// were doing), in the order given, before the pool closes.
func stopBackgroundThenClosePool(stops []func(), closePool func()) {
	for _, stop := range stops {
		stop()
	}
	closePool()
}

// unpublishedEvents is the event sink until the outbox lands: the events a command raises are accepted and dropped, so
// nothing reaches a broker and no sibling context hears of a change. It is replaced by the transactional outbox writer
// with the events change; the commands themselves already call the sink inside their unit of work.
type unpublishedEvents struct{}

// Append accepts and drops the events.
func (unpublishedEvents) Append(context.Context, ...ports.Event) error { return nil }

// app is everything run needs to serve and to close.
type app struct {
	pool      *pgxpool.Pool
	server    *http.Server
	readiness *inboundhttp.Readiness
	purger    *housekeeping.IdempotencyPurger
	sweeper   *housekeeping.SessionSweeper
}

// backgroundStops starts the purge and the session sweep and returns the stops in the order they run: every loop stops
// after its pass in flight, and only then does the pool close.
func (a *app) backgroundStops(ctx context.Context, cfg config) []func() {
	return []func(){startPurger(ctx, a.purger, cfg.purgeInterval), startSweeper(ctx, a.sweeper, cfg.sweepInterval)}
}

// wire runs the migrations, opens the pool and builds the router and the purge over the real adapters.
func wire(ctx context.Context, cfg config, logger *slog.Logger) (*app, error) {
	if err := postgres.RunMigrations(postgres.MigrationsURL(cfg.databaseURL, cfg.migrationsURL)); err != nil {
		return nil, fmt.Errorf("migrations: %w", err)
	}
	pool, err := postgres.NewPool(ctx, cfg.databaseURL)
	if err != nil {
		return nil, err
	}
	metrics, err := telemetry.NewMetrics()
	if err != nil {
		pool.Close()
		return nil, fmt.Errorf("metrics: %w", err)
	}
	uow := postgres.NewUnitOfWork(pool)
	svc := usecases.NewService(usecases.Deps{
		Types: postgres.NewTypeRepo(pool), Units: postgres.NewUnitRepo(pool), Templates: postgres.NewTemplateRepo(pool),
		Inspections: postgres.NewInspectionRepo(pool), Policies: postgres.NewPolicyRepo(pool), Sessions: postgres.NewSessionRepo(pool),
		Licences: postgres.NewLicenceRepo(pool), Feed: postgres.NewLicenceFeed(pool), UoW: uow,
		Clock: system.Clock{}, Ids: system.NewIDGenerator(), Events: unpublishedEvents{},
	})
	idempotency := postgres.NewIdempotencyStore(pool)
	readiness := inboundhttp.NewReadiness(0, 0, inboundhttp.Dependency{Name: "postgres", Check: pool.Ping})
	handler := inboundhttp.NewRouter(&inboundhttp.Server{
		Service: svc, Idempotency: idempotency, UoW: uow, Readiness: readiness,
		Metrics: metrics.Handler(), Observe: metrics.ObserveHTTP, Logger: logger, ServiceName: cfg.serviceName,
	})
	return &app{
		pool: pool, readiness: readiness, server: newHTTPServer(handler),
		purger:  housekeeping.NewIdempotencyPurger(idempotency, system.Clock{}, metrics),
		sweeper: housekeeping.NewSessionSweeper(svc, metrics),
	}, nil
}
