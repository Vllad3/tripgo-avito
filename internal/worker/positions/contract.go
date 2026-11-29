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
		QueueSize(ctx context.Context, size int)
		WorkerActive(ctx context.Context, delta int64)
		PositionRequest(ctx context.Context, result string, duration time.Duration)
	}

	// Ticker скрывает time.Ticker, чтобы тесты задавали тики вручную.
	Ticker interface {
		C() <-chan time.Time
		Stop()
	}

	// TickerFactory создаёт тикер с заданным периодом.
	TickerFactory func(period time.Duration) Ticker
)

// Config — параметры сканера и пула.
type Config struct {
	CheckInterval  time.Duration
	StaleAfter     time.Duration
	Workers        int
	QueueSize      int
	RequestTimeout time.Duration
}

// Options — зависимости, которые не задаются конфигурацией.
type Options struct {
	Log            *slog.Logger
	Metrics        metrics
	TracerProvider trace.TracerProvider
	Ticker         TickerFactory
	Now            func() time.Time
}

type task struct {
	trip trip.StaleTrip
	link trace.SpanContext
}
