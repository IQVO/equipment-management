package telemetry

import (
	"net/http"
	"strconv"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/collectors"
	"github.com/prometheus/client_golang/prometheus/promhttp"
)

// Metrics owns a private Prometheus registry (the Go runtime and process collectors plus the HTTP request counters
// the REST adapter reports into, the purge counter and the session sweep's counters and gauge) and serves it on GET
// /metrics. The outbox and relay gauges join it with the events change.
type Metrics struct {
	registry      *prometheus.Registry
	requests      *prometheus.CounterVec
	durations     *prometheus.HistogramVec
	purged        prometheus.Counter
	sweepEnded    prometheus.Counter
	sweepFailed   prometheus.Counter
	activeSession prometheus.Gauge
}

// NewMetrics builds the registry and registers every collector.
func NewMetrics() (*Metrics, error) {
	m := &Metrics{
		registry: prometheus.NewRegistry(),
		requests: prometheus.NewCounterVec(prometheus.CounterOpts{
			Name: "equipment_management_http_requests_total", Help: "HTTP requests by method, route pattern and status.",
		}, []string{"method", "route", "status"}),
		durations: prometheus.NewHistogramVec(prometheus.HistogramOpts{
			Name: "equipment_management_http_request_duration_seconds", Help: "HTTP request duration by method and route pattern.",
			Buckets: prometheus.DefBuckets,
		}, []string{"method", "route"}),
		purged: prometheus.NewCounter(prometheus.CounterOpts{
			Name: "equipment_management_idempotency_purged_rows_total", Help: "Expired Idempotency-Key answers deleted by the purge.",
		}),
		sweepEnded: prometheus.NewCounter(prometheus.CounterOpts{
			Name: "equipment_management_session_sweep_ended_total", Help: "Sessions the sweep ended because they reached the cap of their site.",
		}),
		sweepFailed: prometheus.NewCounter(prometheus.CounterOpts{
			Name: "equipment_management_session_sweep_failed_total", Help: "Sessions the sweep could not end (an error in their unit of work).",
		}),
		activeSession: prometheus.NewGauge(prometheus.GaugeOpts{
			Name: "equipment_management_sessions_active", Help: "Sessions that are active after the last pass of the sweep, at every site.",
		}),
	}
	for _, c := range []prometheus.Collector{
		collectors.NewGoCollector(), collectors.NewProcessCollector(collectors.ProcessCollectorOpts{}), m.requests, m.durations, m.purged,
		m.sweepEnded, m.sweepFailed, m.activeSession,
	} {
		if err := m.registry.Register(c); err != nil {
			return nil, err
		}
	}
	return m, nil
}

// Handler is the GET /metrics scrape handler.
func (m *Metrics) Handler() http.Handler {
	return promhttp.HandlerFor(m.registry, promhttp.HandlerOpts{})
}

// ObserveHTTP records one finished request; route is the router pattern, never the raw path.
func (m *Metrics) ObserveHTTP(method, route string, status int, took time.Duration) {
	m.requests.WithLabelValues(method, route, strconv.Itoa(status)).Inc()
	m.durations.WithLabelValues(method, route).Observe(took.Seconds())
}

// IdempotencyPurged adds the rows one purge batch deleted to the purged-rows counter.
func (m *Metrics) IdempotencyPurged(n int) { m.purged.Add(float64(n)) }

// SessionsSwept adds what one pass of the session sweep did to the ended and failed counters.
func (m *Metrics) SessionsSwept(ended, failed int) {
	m.sweepEnded.Add(float64(ended))
	m.sweepFailed.Add(float64(failed))
}

// ActiveSessions sets the gauge of the sessions that are active after a pass of the sweep.
func (m *Metrics) ActiveSessions(n int) { m.activeSession.Set(float64(n)) }
