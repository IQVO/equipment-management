package main

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	inboundhttp "github.com/claudioed/equipment-management/internal/adapters/inbound/http"
	"github.com/claudioed/equipment-management/internal/adapters/outbound/events"
	outboundkafka "github.com/claudioed/equipment-management/internal/adapters/outbound/kafka"
	"github.com/claudioed/equipment-management/internal/adapters/outbound/postgres"
	"github.com/claudioed/equipment-management/internal/adapters/outbound/system"
	"github.com/claudioed/equipment-management/internal/adapters/outbound/telemetry"
	"github.com/claudioed/equipment-management/internal/application/housekeeping"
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

// startPurges runs the purge loop in the background: the idempotency purge and the outbox purge on one interval. stop
// ends it after the pass in flight.
func startPurges(ctx context.Context, idempotency *housekeeping.IdempotencyPurger, outbox *housekeeping.OutboxPurger, interval time.Duration) (stop func()) {
	return startLoop(ctx, func(ctx context.Context) { housekeeping.RunPurges(ctx, interval, idempotency, outbox) })
}

// startSweeper runs the session sweep in the background; stop ends it after the pass in flight.
func startSweeper(ctx context.Context, s *housekeeping.SessionSweeper, interval time.Duration) (stop func()) {
	return startLoop(ctx, func(ctx context.Context) { s.Run(ctx, interval) })
}

// startRelay runs the outbox relay in the background. Stopping it ends the claiming of new rows and waits for the send
// in flight: its row is marked published before stop returns.
func startRelay(ctx context.Context, r *postgres.OutboxRelay) (stop func()) {
	return startLoop(ctx, func(ctx context.Context) { _ = r.Run(ctx) })
}

// stopBackgroundThenCloseAdapters is the tail of the exit order: the loops that use the pool stop (and finish what they
// were doing), in the order given, the pool closes, and the Kafka writer closes last. The relay is among the loops, so
// no send is in flight when the writer closes.
func stopBackgroundThenCloseAdapters(stops []func(), closePool, closeProducer func()) {
	for _, stop := range stops {
		stop()
	}
	closePool()
	closeProducer()
}

// app is everything run needs to serve and to close.
type app struct {
	pool          *pgxpool.Pool
	server        *http.Server
	readiness     *inboundhttp.Readiness
	purger        *housekeeping.IdempotencyPurger
	outboxPurger  *housekeeping.OutboxPurger
	sweeper       *housekeeping.SessionSweeper
	relay         *postgres.OutboxRelay
	closeProducer func()
}

// backgroundStops starts the relay, the purge loop and the session sweep and returns the stops in the order they run:
// every loop stops after its pass in flight, the relay first, and only then does the pool close.
func (a *app) backgroundStops(ctx context.Context, cfg config) []func() {
	return []func(){
		startRelay(ctx, a.relay),
		startPurges(ctx, a.purger, a.outboxPurger, cfg.purgeInterval),
		startSweeper(ctx, a.sweeper, cfg.sweepInterval),
	}
}

// newOutboxRelay builds the relay from the configuration: every outbox variable that shapes it is applied here and
// nowhere else, the cap inline as the fleet sensor requires of every composition root.
func newOutboxRelay(pool *pgxpool.Pool, sink postgres.Sink, logger *slog.Logger, cfg config, obs postgres.RelayObserver) *postgres.OutboxRelay {
	return postgres.NewOutboxRelay(pool, sink, logger,
		postgres.WithInterval(cfg.relayInterval), postgres.WithBatchSize(cfg.relayBatch),
		postgres.WithMaxAttempts(cfg.maxAttempts), postgres.WithObserver(obs))
}

// wire runs the migrations, opens the pool and builds the router, the relay and the loops over the real adapters.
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
	business, err := telemetry.NewBusiness()
	if err != nil {
		pool.Close()
		return nil, fmt.Errorf("metrics: %w", err)
	}
	outbox := postgres.NewOutboxStore(pool)
	if err := metrics.WatchOutbox(func(ctx context.Context) (telemetry.Backlog, error) {
		b, err := outbox.Backlog(ctx, cfg.maxAttempts)
		return telemetry.Backlog{Pending: b.Pending, Parked: b.Parked, OldestAge: b.OldestAge}, err
	}); err != nil {
		pool.Close()
		return nil, fmt.Errorf("metrics: %w", err)
	}
	uow := postgres.NewUnitOfWork(pool)
	svc := usecases.NewService(usecases.Deps{
		Types: postgres.NewTypeRepo(pool), Units: postgres.NewUnitRepo(pool), Templates: postgres.NewTemplateRepo(pool),
		Inspections: postgres.NewInspectionRepo(pool), Policies: postgres.NewPolicyRepo(pool), Sessions: postgres.NewSessionRepo(pool),
		Licences: postgres.NewLicenceRepo(pool), Feed: postgres.NewLicenceFeed(pool), UoW: uow,
		Clock: system.Clock{}, Ids: system.NewIDGenerator(), Events: postgres.NewOutboxWriter(pool, events.Encoder{}),
		Metrics: business,
	})
	idempotency := postgres.NewIdempotencyStore(pool)
	// Readiness is Postgres only: the outbox absorbs a broker outage, so a Kafka that is down must not take the API out of
	// service. The pending and oldest-age gauges are the signal for the relay.
	readiness := inboundhttp.NewReadiness(0, 0, inboundhttp.Dependency{Name: "postgres", Check: pool.Ping})
	handler := inboundhttp.NewRouter(&inboundhttp.Server{
		Service: svc, Idempotency: idempotency, UoW: uow, Readiness: readiness,
		Metrics: metrics.Handler(), Observe: metrics.ObserveHTTP, Logger: logger, ServiceName: cfg.serviceName,
	})
	sink := outboundkafka.NewSink(cfg.kafkaBrokers)
	return &app{
		pool: pool, readiness: readiness, server: newHTTPServer(handler),
		purger:        housekeeping.NewIdempotencyPurger(idempotency, system.Clock{}, metrics),
		outboxPurger:  housekeeping.NewOutboxPurger(outbox, system.Clock{}, cfg.retention, metrics),
		sweeper:       housekeeping.NewSessionSweeper(svc, metrics),
		relay:         newOutboxRelay(pool, sink, logger, cfg, metrics),
		closeProducer: func() { _ = sink.Close() },
	}, nil
}
