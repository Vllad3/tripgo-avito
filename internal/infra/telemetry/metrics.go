package telemetry

import (
	"context"
	"fmt"
	"sync"
	"sync/atomic"
	"time"

	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/metric"
)

type HTTPMetrics struct {
	RequestDuration metric.Float64Histogram
	ActiveRequests  metric.Int64UpDownCounter
}

type TripMetrics struct {
	created   metric.Int64Counter
	completed metric.Int64Counter
	active    metric.Int64UpDownCounter
}

type PositionMetrics struct {
	saved metric.Int64Counter
}

func NewHTTPMetrics(mp metric.MeterProvider) (*HTTPMetrics, error) {
	meter := mp.Meter(serviceName)

	reqDuration, err := meter.Float64Histogram(
		"http.server.request.duration",
		metric.WithDescription("Duration of inbound HTTP requests."),
		metric.WithUnit("s"),
		metric.WithExplicitBucketBoundaries(
			0.005, 0.01, 0.025, 0.05, 0.1, 0.25, 0.5, 1, 2.5, 5, 10,
		),
	)
	if err != nil {
		return nil, fmt.Errorf("create http.server.request.duration: %w", err)
	}

	active, err := meter.Int64UpDownCounter(
		"http.server.active_requests",
		metric.WithDescription("Number of inbound HTTP requests in flight."),
		metric.WithUnit("{request}"),
	)
	if err != nil {
		return nil, fmt.Errorf("create http.server.active_requests: %w", err)
	}

	return &HTTPMetrics{RequestDuration: reqDuration, ActiveRequests: active}, nil
}

func NewTripMetrics(mp metric.MeterProvider) (*TripMetrics, error) {
	meter := mp.Meter(serviceName)

	created, err := meter.Int64Counter(
		"tripgo.trips.created",
		metric.WithDescription("Number of trips created successfully."),
		metric.WithUnit("{trip}"),
	)
	if err != nil {
		return nil, fmt.Errorf("create tripgo.trips.created: %w", err)
	}

	completed, err := meter.Int64Counter(
		"tripgo.trips.completed",
		metric.WithDescription("Number of trips completed successfully."),
		metric.WithUnit("{trip}"),
	)
	if err != nil {
		return nil, fmt.Errorf("create tripgo.trips.completed: %w", err)
	}

	active, err := meter.Int64UpDownCounter(
		"tripgo.trips.active",
		metric.WithDescription("Number of trips currently active."),
		metric.WithUnit("{trip}"),
	)
	if err != nil {
		return nil, fmt.Errorf("create tripgo.trips.active: %w", err)
	}

	return &TripMetrics{
		created:   created,
		completed: completed,
		active:    active,
	}, nil
}

func (m *TripMetrics) TripCreated(ctx context.Context) {
	m.created.Add(ctx, 1)
	m.active.Add(ctx, 1)
}

func (m *TripMetrics) TripCompleted(ctx context.Context) {
	m.completed.Add(ctx, 1)
	m.active.Add(ctx, -1)
}

func NewPositionMetrics(mp metric.MeterProvider) (*PositionMetrics, error) {
	meter := mp.Meter(serviceName)

	saved, err := meter.Int64Counter(
		"tripgo.positions.saved",
		metric.WithDescription("Number of trip positions saved."),
		metric.WithUnit("{position}"),
	)
	if err != nil {
		return nil, fmt.Errorf("create tripgo.positions.saved: %w", err)
	}

	return &PositionMetrics{saved: saved}, nil
}

func (m *PositionMetrics) PositionSaved(ctx context.Context) {
	m.saved.Add(ctx, 1)
}

type PositionWorkerMetrics struct {
	staleChecks     metric.Int64Counter
	workersActive   metric.Int64Gauge
	requests        metric.Int64Counter
	requestDuration metric.Float64Histogram

	queueLenMu sync.RWMutex
	queueLen   func() int64
	active     int64
}

func NewPositionWorkerMetrics(mp metric.MeterProvider) (*PositionWorkerMetrics, error) {
	meter := mp.Meter(serviceName)

	staleChecks, err := meter.Int64Counter(
		"tripgo.stale_checks",
		metric.WithDescription("Result of putting a stale trip into the queue."),
		metric.WithUnit("{check}"),
	)
	if err != nil {
		return nil, fmt.Errorf("create tripgo.stale_checks: %w", err)
	}

	m := &PositionWorkerMetrics{}

	_, err = meter.Int64ObservableGauge(
		"tripgo.position_requests.queue.size",
		metric.WithDescription("Number of position requests currently queued."),
		metric.WithUnit("{request}"),
		metric.WithInt64Callback(func(_ context.Context, observer metric.Int64Observer) error {
			m.queueLenMu.RLock()
			fn := m.queueLen
			m.queueLenMu.RUnlock()
			if fn != nil {
				observer.Observe(fn())
			}
			return nil
		}),
	)
	if err != nil {
		return nil, fmt.Errorf("create tripgo.position_requests.queue.size: %w", err)
	}

	workersActive, err := meter.Int64Gauge(
		"tripgo.position_requests.workers.active",
		metric.WithDescription("Number of workers currently processing a request."),
		metric.WithUnit("{worker}"),
	)
	if err != nil {
		return nil, fmt.Errorf("create tripgo.position_requests.workers.active: %w", err)
	}

	requests, err := meter.Int64Counter(
		"tripgo.position_requests",
		metric.WithDescription("Result of a position request attempt."),
		metric.WithUnit("{request}"),
	)
	if err != nil {
		return nil, fmt.Errorf("create tripgo.position_requests: %w", err)
	}

	requestDuration, err := meter.Float64Histogram(
		"tripgo.position_requests.duration",
		metric.WithDescription("Duration of a position request."),
		metric.WithUnit("s"),
		metric.WithExplicitBucketBoundaries(
			0.005, 0.01, 0.025, 0.05, 0.1, 0.25, 0.5, 1, 2.5, 5, 10,
		),
	)
	if err != nil {
		return nil, fmt.Errorf("create tripgo.position_requests.duration: %w", err)
	}

	m.staleChecks = staleChecks
	m.workersActive = workersActive
	m.requests = requests
	m.requestDuration = requestDuration
	return m, nil
}

func (m *PositionWorkerMetrics) ObserveQueueSize(fn func() int64) {
	m.queueLenMu.Lock()
	m.queueLen = fn
	m.queueLenMu.Unlock()
}

func (m *PositionWorkerMetrics) StaleCheck(ctx context.Context, result string) {
	m.staleChecks.Add(ctx, 1, metric.WithAttributes(attribute.String("result", result)))
}

func (m *PositionWorkerMetrics) WorkerActive(ctx context.Context, delta int64) {
	m.workersActive.Record(ctx, atomic.AddInt64(&m.active, delta))
}

func (m *PositionWorkerMetrics) PositionRequest(ctx context.Context, result string, duration time.Duration) {
	attrs := metric.WithAttributes(attribute.String("result", result))
	m.requests.Add(ctx, 1, attrs)

	if result == "cancelled" {
		return
	}
	m.requestDuration.Record(ctx, duration.Seconds(), attrs)
}
