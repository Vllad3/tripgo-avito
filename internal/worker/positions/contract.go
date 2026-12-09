package positions

import (
	"context"
	"log/slog"
	"time"

	"github.com/google/uuid"
	"go.opentelemetry.io/otel/trace"

	"github.com/Vllad3/tripgo-avito/internal/domain/trip"
)

//go:generate go tool mockgen -source ${GOFILE} -destination mocks_test.go -package ${GOPACKAGE}_test

type (
	tripRepository interface {
		StaleTrips(ctx context.Context, staleAfter time.Duration) ([]trip.StaleTrip, error)
	}

	pusher interface {
		RequestPosition(ctx context.Context, tripID, driverID uuid.UUID) error
	}

	metrics interface {
		StaleCheck(ctx context.Context, result string)
		WorkerActive(ctx context.Context, delta int64)
		PositionRequest(ctx context.Context, result string, duration time.Duration)
	}

	Ticker interface {
		C() <-chan time.Time
		Stop()
	}

	TickerFactory func(period time.Duration) Ticker
)

type Config struct {
	CheckInterval  time.Duration
	StaleAfter     time.Duration
	Workers        int
	QueueSize      int
	RequestTimeout time.Duration
}

type Options struct {
	Log            *slog.Logger
	Metrics        metrics
	TracerProvider trace.TracerProvider
	Ticker         TickerFactory
	Now            func() time.Time
}

type task struct {
	trip  trip.StaleTrip
	link  trace.SpanContext
	token uint64
}
