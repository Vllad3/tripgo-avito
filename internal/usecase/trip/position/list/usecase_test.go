package list_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
	"go.uber.org/mock/gomock"

	"github.com/Vllad3/tripgo-avito/internal/domain/trip"
	"github.com/Vllad3/tripgo-avito/internal/usecase/trip/position/list"
)

var tripID = uuid.MustParse("1f0a9c62-4a1c-4f2e-9d33-2a4bb0f0b111")

func TestUseCase_Success(t *testing.T) {
	ctrl := gomock.NewController(t)
	trips := NewMocktripRepository(ctrl)
	positions := NewMockpositionRepository(ctrl)
	uc := list.New(trips, positions)

	want := []trip.Position{
		{ID: 1, TripID: tripID, RecordedAt: time.Date(2026, 11, 30, 12, 0, 0, 0, time.UTC)},
		{ID: 2, TripID: tripID, RecordedAt: time.Date(2026, 11, 30, 12, 1, 0, 0, time.UTC)},
	}
	trips.EXPECT().Get(gomock.Any(), tripID).Return(&trip.Trip{ID: tripID}, nil)
	positions.EXPECT().ListPositions(gomock.Any(), tripID).Return(want, nil)

	got, err := uc.Execute(context.Background(), tripID)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(got) != len(want) {
		t.Fatalf("positions = %d, want %d", len(got), len(want))
	}
	for i := range want {
		if got[i].ID != want[i].ID {
			t.Errorf("position %d id = %d, want %d", i, got[i].ID, want[i].ID)
		}
	}
}

func TestUseCase_TripNotFound(t *testing.T) {
	ctrl := gomock.NewController(t)
	trips := NewMocktripRepository(ctrl)
	positions := NewMockpositionRepository(ctrl)
	uc := list.New(trips, positions)

	trips.EXPECT().Get(gomock.Any(), tripID).Return(nil, trip.ErrTripNotFound)

	_, err := uc.Execute(context.Background(), tripID)

	if !errors.Is(err, trip.ErrTripNotFound) {
		t.Fatalf("error = %v, want ErrTripNotFound", err)
	}
}

func TestUseCase_ListError(t *testing.T) {
	ctrl := gomock.NewController(t)
	trips := NewMocktripRepository(ctrl)
	positions := NewMockpositionRepository(ctrl)
	uc := list.New(trips, positions)
	repoErr := errors.New("db is down")

	trips.EXPECT().Get(gomock.Any(), tripID).Return(&trip.Trip{ID: tripID}, nil)
	positions.EXPECT().ListPositions(gomock.Any(), tripID).Return(nil, repoErr)

	_, err := uc.Execute(context.Background(), tripID)

	if !errors.Is(err, repoErr) {
		t.Fatalf("error = %v, want wrapped %v", err, repoErr)
	}
}
