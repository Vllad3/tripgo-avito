package tripcompleted

import (
	"context"
	"time"

	"github.com/google/uuid"

	"github.com/Vllad3/tripgo-avito/internal/domain/trip"
	"github.com/Vllad3/tripgo-avito/internal/infra/kafka"
)

type producer interface {
	Publish(ctx context.Context, msg kafka.Message) error
}

type metrics interface {
	Publish(ctx context.Context, destination, eventType, result string, duration time.Duration)
}

type finishUseCase interface {
	Execute(ctx context.Context, id uuid.UUID) (*trip.Trip, error)
}
