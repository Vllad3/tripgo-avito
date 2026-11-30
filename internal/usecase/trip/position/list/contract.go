package list

import (
	"context"

	"github.com/google/uuid"

	"github.com/Vllad3/tripgo-avito/internal/domain/trip"
)

//go:generate go tool mockgen -source ${GOFILE} -destination mocks_test.go -package ${GOPACKAGE}_test

type (
	tripRepository interface {
		Get(ctx context.Context, id uuid.UUID) (*trip.Trip, error)
	}

	positionRepository interface {
		ListPositions(ctx context.Context, tripID uuid.UUID) ([]trip.Position, error)
	}
)
