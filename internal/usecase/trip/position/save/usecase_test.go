package save_test

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"testing"
	"time"

	"github.com/google/uuid"
	"go.uber.org/mock/gomock"

	"github.com/Vllad3/tripgo-avito/internal/domain/trip"
	"github.com/Vllad3/tripgo-avito/internal/usecase/trip/position/save"
)

var tripID = uuid.MustParse("1f0a9c62-4a1c-4f2e-9d33-2a4bb0f0b111")

func newUseCase(t *testing.T, now time.Time) (*save.UseCase, *MockpositionRepository, *MocktxManager, *Mockcanceller, *Mockmetrics) {
	t.Helper()

	ctrl := gomock.NewController(t)
	positions := NewMockpositionRepository(ctrl)
	tx := NewMocktxManager(ctrl)
	cancel := NewMockcanceller(ctrl)
	metrics := NewMockmetrics(ctrl)

	uc := save.New(
		positions,
		tx,
		cancel,
		slog.New(slog.NewTextHandler(io.Discard, nil)),
		metrics,
		func() time.Time { return now },
	)
	return uc, positions, tx, cancel, metrics
}

func validInput(now time.Time) save.Input {
	return save.Input{
		TripID:     tripID,
		Point:      trip.Point{Latitude: 59.9350, Longitude: 30.3350},
		RecordedAt: now.Add(-10 * time.Second),
	}
}

func TestUseCase_Success(t *testing.T) {
	now := time.Date(2026, 11, 30, 12, 0, 0, 0, time.UTC)
	uc, positions, tx, cancel, metrics := newUseCase(t, now)
	in := validInput(now)

	tx.EXPECT().Do(gomock.Any(), gomock.Any()).DoAndReturn(
		func(ctx context.Context, fn func(context.Context) error) error {
			return fn(ctx)
		},
	)
	positions.EXPECT().TouchLastPosition(gomock.Any(), tripID, in.RecordedAt).Return(nil)
	positions.EXPECT().InsertPosition(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, p *trip.Position) error {
			p.ID = 42
			return nil
		},
	)
	cancel.EXPECT().Cancel(tripID)
	metrics.EXPECT().PositionSaved(gomock.Any())

	got, err := uc.Execute(context.Background(), in)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got.ID != 42 || got.TripID != tripID || got.Point != in.Point {
		t.Errorf("position = %+v", got)
	}
	if !got.RecordedAt.Equal(in.RecordedAt.UTC()) {
		t.Errorf("recorded_at = %v, want %v", got.RecordedAt, in.RecordedAt.UTC())
	}
}

func TestUseCase_Validation(t *testing.T) {
	now := time.Date(2026, 11, 30, 12, 0, 0, 0, time.UTC)

	tests := []struct {
		name   string
		mutate func(*save.Input)
	}{
		{name: "latitude out of range", mutate: func(in *save.Input) { in.Point.Latitude = 91 }},
		{name: "longitude out of range", mutate: func(in *save.Input) { in.Point.Longitude = 181 }},
		{name: "recorded_at in the future", mutate: func(in *save.Input) { in.RecordedAt = now.Add(2 * time.Minute) }},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			uc, _, _, _, _ := newUseCase(t, now)
			in := validInput(now)
			tt.mutate(&in)

			_, err := uc.Execute(context.Background(), in)

			var vErr *trip.ValidationError
			if !errors.As(err, &vErr) {
				t.Fatalf("error = %v, want *ValidationError", err)
			}
		})
	}
}

func TestUseCase_RepositoryError(t *testing.T) {
	now := time.Date(2026, 11, 30, 12, 0, 0, 0, time.UTC)
	repoErr := errors.New("db is down")

	tests := []struct {
		name  string
		setup func(*MockpositionRepository)
	}{
		{
			name: "touch fails",
			setup: func(p *MockpositionRepository) {
				p.EXPECT().TouchLastPosition(gomock.Any(), tripID, gomock.Any()).Return(repoErr)
			},
		},
		{
			name: "insert fails",
			setup: func(p *MockpositionRepository) {
				p.EXPECT().TouchLastPosition(gomock.Any(), tripID, gomock.Any()).Return(nil)
				p.EXPECT().InsertPosition(gomock.Any(), gomock.Any()).Return(repoErr)
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			uc, positions, tx, _, _ := newUseCase(t, now)
			tx.EXPECT().Do(gomock.Any(), gomock.Any()).DoAndReturn(
				func(ctx context.Context, fn func(context.Context) error) error {
					return fn(ctx)
				},
			)
			tt.setup(positions)

			_, err := uc.Execute(context.Background(), validInput(now))

			if !errors.Is(err, repoErr) {
				t.Fatalf("error = %v, want wrapped %v", err, repoErr)
			}
		})
	}
}
