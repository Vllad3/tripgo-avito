package trip

import (
	"time"

	"github.com/google/uuid"
)

const positionFutureTolerance = time.Minute

type Position struct {
	ID         int64
	TripID     uuid.UUID
	Point      Point
	RecordedAt time.Time
}

func NewPosition(tripID uuid.UUID, point Point, recordedAt, now time.Time) (*Position, error) {
	if err := point.validate("coordinates"); err != nil {
		return nil, err
	}
	if recordedAt.IsZero() {
		return nil, &ValidationError{Field: "recorded_at", Message: "must not be empty"}
	}
	if recordedAt.After(now.Add(positionFutureTolerance)) {
		return nil, &ValidationError{Field: "recorded_at", Message: "must not be in the future by more than 1 minute"}
	}

	return &Position{
		TripID:     tripID,
		Point:      point,
		RecordedAt: recordedAt.UTC(),
	}, nil
}
