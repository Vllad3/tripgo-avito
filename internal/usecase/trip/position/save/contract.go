package save

import (
	"context"
	"time"

	"github.com/google/uuid"

	"github.com/Vllad3/tripgo-avito/internal/domain/trip"
)

//go:generate go tool mockgen -source ${GOFILE} -destination mocks_test.go -package ${GOPACKAGE}_test

type (
	positionRepository interface {
		TouchLastPosition(ctx context.Context, tripID uuid.UUID, recordedAt time.Time) error
		InsertPosition(ctx context.Context, p *trip.Position) error
	}

	txManager interface {
		Do(ctx context.Context, fn func(ctx context.Context) error) error
	}

	canceller interface {
		Cancel(tripID uuid.UUID)
	}

	metrics interface {
		PositionSaved(ctx context.Context)
	}
)
