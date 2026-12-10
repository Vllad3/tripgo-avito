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

type RPCServerMetrics struct {
	duration metric.Float64Histogram
}

type RPCClientMetrics struct {
	duration metric.Float64Histogram
}

type EventMetrics struct {
	publishDuration metric.Float64Histogram
	published       metric.Int64Counter
}

type CommandMetrics struct {
	consumed metric.Int64Counter
	lag      metric.Int64Gauge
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

func newRPCDuration(mp metric.MeterProvider) (metric.Float64Histogram, error) {
	return mp.Meter(serviceName).Float64Histogram(
		"rpc.server.duration",
		metric.WithDescription("Duration of inbound gRPC calls."),
		metric.WithUnit("s"),
		metric.WithExplicitBucketBoundaries(
			0.005, 0.01, 0.025, 0.05, 0.1, 0.25, 0.5, 1, 2.5, 5, 10,
		),
	)
}

func NewRPCServerMetrics(mp metric.MeterProvider) (*RPCServerMetrics, error) {
	duration, err := newRPCDuration(mp)
	if err != nil {
		return nil, fmt.Errorf("create rpc.server.duration: %w", err)
	}
	return &RPCServerMetrics{duration: duration}, nil
}

func (m *RPCServerMetrics) RPC(ctx context.Context, method, code string, duration time.Duration) {
	m.duration.Record(ctx, duration.Seconds(), metric.WithAttributes(
		attribute.String("rpc.method", method),
		attribute.String("rpc.grpc.status_code", code),
	))
}

func NewRPCClientMetrics(mp metric.MeterProvider) (*RPCClientMetrics, error) {
	duration, err := mp.Meter(serviceName).Float64Histogram(
		"rpc.client.duration",
		metric.WithDescription("Duration of outbound gRPC calls."),
		metric.WithUnit("s"),
		metric.WithExplicitBucketBoundaries(
			0.005, 0.01, 0.025, 0.05, 0.1, 0.25, 0.5, 1, 2.5, 5, 10,
		),
	)
	if err != nil {
		return nil, fmt.Errorf("create rpc.client.duration: %w", err)
	}
	return &RPCClientMetrics{duration: duration}, nil
}

func (m *RPCClientMetrics) RPC(ctx context.Context, method, code string, duration time.Duration) {
	m.duration.Record(ctx, duration.Seconds(), metric.WithAttributes(
		attribute.String("rpc.method", method),
		attribute.String("rpc.grpc.status_code", code),
	))
}

func NewEventMetrics(mp metric.MeterProvider) (*EventMetrics, error) {
	meter := mp.Meter(serviceName)

	publishDuration, err := meter.Float64Histogram(
		"messaging.publish.duration",
		metric.WithDescription("Duration of publishing a message to a topic."),
		metric.WithUnit("s"),
		metric.WithExplicitBucketBoundaries(
			0.005, 0.01, 0.025, 0.05, 0.1, 0.25, 0.5, 1, 2.5, 5, 10,
		),
	)
	if err != nil {
		return nil, fmt.Errorf("create messaging.publish.duration: %w", err)
	}

	published, err := meter.Int64Counter(
		"tripgo.events.published",
		metric.WithDescription("Result of publishing a domain event."),
		metric.WithUnit("{event}"),
	)
	if err != nil {
		return nil, fmt.Errorf("create tripgo.events.published: %w", err)
	}

	return &EventMetrics{publishDuration: publishDuration, published: published}, nil
}

func (m *EventMetrics) Publish(ctx context.Context, destination, eventType, result string, duration time.Duration) {
	m.publishDuration.Record(ctx, duration.Seconds(), metric.WithAttributes(
		attribute.String("messaging.destination.name", destination),
	))
	m.published.Add(ctx, 1, metric.WithAttributes(
		attribute.String("event_type", eventType),
		attribute.String("result", result),
	))
}

func NewCommandMetrics(mp metric.MeterProvider) (*CommandMetrics, error) {
	meter := mp.Meter(serviceName)

	consumed, err := meter.Int64Counter(
		"tripgo.commands.consumed",
		metric.WithDescription("Result of consuming a command."),
		metric.WithUnit("{command}"),
	)
	if err != nil {
		return nil, fmt.Errorf("create tripgo.commands.consumed: %w", err)
	}

	lag, err := meter.Int64Gauge(
		"tripgo.consumer.lag",
		metric.WithDescription("Number of messages in the topic not yet consumed."),
		metric.WithUnit("{message}"),
	)
	if err != nil {
		return nil, fmt.Errorf("create tripgo.consumer.lag: %w", err)
	}

	return &CommandMetrics{consumed: consumed, lag: lag}, nil
}

func (m *CommandMetrics) CommandConsumed(ctx context.Context, result string) {
	m.consumed.Add(ctx, 1, metric.WithAttributes(attribute.String("result", result)))
}

func (m *CommandMetrics) ConsumerLag(ctx context.Context, lag int64) {
	m.lag.Record(ctx, lag)
}
