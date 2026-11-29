//go:build integration

package trip_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"

	domain "github.com/Vllad3/tripgo-avito/internal/domain/trip"
)

func (e *env) savePosition(t *testing.T, tripID uuid.UUID, point domain.Point, recordedAt time.Time) *domain.Position {
	t.Helper()

	p := &domain.Position{TripID: tripID, Point: point, RecordedAt: recordedAt}
	err := e.tx.Do(context.Background(), func(ctx context.Context) error {
		if err := e.repo.TouchLastPosition(ctx, tripID, recordedAt); err != nil {
			return err
		}
		return e.repo.InsertPosition(ctx, p)
	})
	if err != nil {
		t.Fatalf("save position: %v", err)
	}

	return p
}

func TestRepository_SavePosition_OutOfOrderKeepsLatest(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	tr := e.newTrip(t, uuid.New())
	if err := e.repo.Save(ctx, tr); err != nil {
		t.Fatalf("save trip: %v", err)
	}

	later := time.Now().UTC().Truncate(time.Microsecond)
	earlier := later.Add(-time.Hour)

	laterPosition := e.savePosition(t, tr.ID, domain.Point{Latitude: 59.94, Longitude: 30.34}, later)
	earlierPosition := e.savePosition(t, tr.ID, domain.Point{Latitude: 59.93, Longitude: 30.33}, earlier)

	got, err := e.repo.Get(ctx, tr.ID)
	if err != nil {
		t.Fatalf("get trip: %v", err)
	}
	if got.LastPositionAt == nil || !got.LastPositionAt.Equal(later) {
		t.Fatalf("last_position_at = %v, want %v", got.LastPositionAt, later)
	}

	positions, err := e.repo.ListPositions(ctx, tr.ID)
	if err != nil {
		t.Fatalf("list positions: %v", err)
	}
	if len(positions) != 2 {
		t.Fatalf("positions = %d, want 2", len(positions))
	}
	if positions[0].ID != earlierPosition.ID || positions[1].ID != laterPosition.ID {
		t.Errorf("positions order = %d/%d, want earlier/later (%d/%d)",
			positions[0].ID, positions[1].ID, earlierPosition.ID, laterPosition.ID)
	}
	if !positions[0].RecordedAt.Equal(earlier) || !positions[1].RecordedAt.Equal(later) {
		t.Errorf("recorded_at = %v/%v, want %v/%v",
			positions[0].RecordedAt, positions[1].RecordedAt, earlier, later)
	}
}

func TestRepository_SavePosition_CompletedTrip(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	tr := e.newTrip(t, uuid.New())
	if err := e.repo.Save(ctx, tr); err != nil {
		t.Fatalf("save trip: %v", err)
	}
	if err := tr.Finish(time.Now().UTC()); err != nil {
		t.Fatalf("finish trip: %v", err)
	}
	if err := e.repo.Update(ctx, tr); err != nil {
		t.Fatalf("update trip: %v", err)
	}

	err := e.repo.TouchLastPosition(ctx, tr.ID, time.Now().UTC())

	if !errors.Is(err, domain.ErrTripCompleted) {
		t.Fatalf("error = %v, want ErrTripCompleted", err)
	}
}

func TestRepository_TouchLastPosition_NotFound(t *testing.T) {
	e := newEnv(t)

	err := e.repo.TouchLastPosition(context.Background(), uuid.New(), time.Now().UTC())

	if !errors.Is(err, domain.ErrTripNotFound) {
		t.Fatalf("error = %v, want ErrTripNotFound", err)
	}
}

func TestRepository_SavePosition_RollsBackAtomically(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	tr := e.newTrip(t, uuid.New())
	if err := e.repo.Save(ctx, tr); err != nil {
		t.Fatalf("save trip: %v", err)
	}

	now := time.Now().UTC().Truncate(time.Microsecond)
	err := e.tx.Do(ctx, func(ctx context.Context) error {
		p := &domain.Position{
			TripID:     tr.ID,
			Point:      domain.Point{Latitude: 59.93, Longitude: 30.33},
			RecordedAt: now,
		}
		if err := e.repo.InsertPosition(ctx, p); err != nil {
			return err
		}
		return e.repo.TouchLastPosition(ctx, uuid.New(), now)
	})
	if err == nil {
		t.Fatal("expected an error from touching a missing trip")
	}

	got, err := e.repo.Get(ctx, tr.ID)
	if err != nil {
		t.Fatalf("get trip: %v", err)
	}
	if got.LastPositionAt != nil {
		t.Errorf("last_position_at = %v, want nil after rollback", got.LastPositionAt)
	}

	positions, err := e.repo.ListPositions(ctx, tr.ID)
	if err != nil {
		t.Fatalf("list positions: %v", err)
	}
	if len(positions) != 0 {
		t.Errorf("positions = %d, want 0 after rollback", len(positions))
	}
}

func TestRepository_ListPositions_SortedByRecordedAtThenID(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	tr := e.newTrip(t, uuid.New())
	if err := e.repo.Save(ctx, tr); err != nil {
		t.Fatalf("save trip: %v", err)
	}

	same := time.Now().UTC().Truncate(time.Microsecond)
	first := e.savePosition(t, tr.ID, domain.Point{Latitude: 59.91, Longitude: 30.31}, same.Add(-time.Minute))
	second := e.savePosition(t, tr.ID, domain.Point{Latitude: 59.92, Longitude: 30.32}, same)
	third := e.savePosition(t, tr.ID, domain.Point{Latitude: 59.93, Longitude: 30.33}, same)

	positions, err := e.repo.ListPositions(ctx, tr.ID)
	if err != nil {
		t.Fatalf("list positions: %v", err)
	}
	if len(positions) != 3 {
		t.Fatalf("positions = %d, want 3", len(positions))
	}
	want := []int64{first.ID, second.ID, third.ID}
	for i, id := range want {
		if positions[i].ID != id {
			t.Errorf("position %d id = %d, want %d", i, positions[i].ID, id)
		}
	}
}
