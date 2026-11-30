package save

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	"github.com/google/uuid"

	"github.com/Vllad3/tripgo-avito/internal/domain/trip"
)

type Input struct {
	TripID     uuid.UUID
	Point      trip.Point
	RecordedAt time.Time
}

type UseCase struct {
	positions positionRepository
	tx        txManager
	canceller canceller
	log       *slog.Logger
	metrics   metrics
	now       func() time.Time
}

func New(
	positions positionRepository,
	tx txManager,
	canceller canceller,
	log *slog.Logger,
	metrics metrics,
	now func() time.Time,
) *UseCase {
	return &UseCase{
		positions: positions,
		tx:        tx,
		canceller: canceller,
		log:       log,
		metrics:   metrics,
		now:       now,
	}
}

func (u *UseCase) Execute(ctx context.Context, in Input) (*trip.Position, error) {
	position, err := trip.NewPosition(in.TripID, in.Point, in.RecordedAt, u.now())
	if err != nil {
		return nil, err
	}

	err = u.tx.Do(ctx, func(ctx context.Context) error {
		if err := u.positions.TouchLastPosition(ctx, position.TripID, position.RecordedAt); err != nil {
			return err
		}
		return u.positions.InsertPosition(ctx, position)
	})
	if err != nil {
		return nil, fmt.Errorf("save position: %w", err)
	}

	u.canceller.Cancel(position.TripID)
	u.metrics.PositionSaved(ctx)
	u.log.DebugContext(ctx, "trip position saved", slog.String("trip_id", position.TripID.String()))

	return position, nil
}
