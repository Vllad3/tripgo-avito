package trip_test

import (
	"errors"
	"math"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/Vllad3/tripgo-avito/internal/domain/trip"
)

func TestNewPosition(t *testing.T) {
	now := time.Date(2026, 11, 30, 12, 0, 0, 0, time.UTC)
	tripID := uuid.MustParse("1f0a9c62-4a1c-4f2e-9d33-2a4bb0f0b111")

	tests := []struct {
		name       string
		tripID     uuid.UUID
		point      trip.Point
		recordedAt time.Time
		wantField  string
	}{
		{
			name:       "valid",
			tripID:     tripID,
			point:      trip.Point{Latitude: 59.9350, Longitude: 30.3350},
			recordedAt: now.Add(-time.Minute),
		},
		{
			name:       "boundary coordinates",
			tripID:     tripID,
			point:      trip.Point{Latitude: -90, Longitude: 180},
			recordedAt: now,
		},
		{
			name:       "recorded_at within one minute in the future",
			tripID:     tripID,
			point:      trip.Point{Latitude: 59.9350, Longitude: 30.3350},
			recordedAt: now.Add(time.Minute),
		},
		{
			name:       "existing trip is checked by repository, not domain",
			tripID:     uuid.Nil,
			point:      trip.Point{Latitude: 59.9350, Longitude: 30.3350},
			recordedAt: now,
		},
		{
			name:       "latitude above range",
			tripID:     tripID,
			point:      trip.Point{Latitude: 90.0001, Longitude: 30.3350},
			recordedAt: now,
			wantField:  "coordinates.latitude",
		},
		{
			name:       "latitude is NaN",
			tripID:     tripID,
			point:      trip.Point{Latitude: math.NaN(), Longitude: 30.3350},
			recordedAt: now,
			wantField:  "coordinates.latitude",
		},
		{
			name:       "longitude below range",
			tripID:     tripID,
			point:      trip.Point{Latitude: 59.9350, Longitude: -180.1},
			recordedAt: now,
			wantField:  "coordinates.longitude",
		},
		{
			name:       "empty recorded_at",
			tripID:     tripID,
			point:      trip.Point{Latitude: 59.9350, Longitude: 30.3350},
			recordedAt: time.Time{},
			wantField:  "recorded_at",
		},
		{
			name:       "recorded_at in the future by more than one minute",
			tripID:     tripID,
			point:      trip.Point{Latitude: 59.9350, Longitude: 30.3350},
			recordedAt: now.Add(time.Minute + time.Second),
			wantField:  "recorded_at",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := trip.NewPosition(tt.tripID, tt.point, tt.recordedAt, now)

			if tt.wantField == "" {
				if err != nil {
					t.Fatalf("unexpected error: %v", err)
				}
				if got.TripID != tt.tripID || got.Point != tt.point {
					t.Errorf("position = %+v", got)
				}
				if !got.RecordedAt.Equal(tt.recordedAt.UTC()) {
					t.Errorf("recorded_at = %v, want %v", got.RecordedAt, tt.recordedAt.UTC())
				}
				return
			}

			var vErr *trip.ValidationError
			if !errors.As(err, &vErr) {
				t.Fatalf("error = %v, want *ValidationError", err)
			}
			if vErr.Field != tt.wantField {
				t.Errorf("field = %q, want %q", vErr.Field, tt.wantField)
			}
			if got != nil {
				t.Errorf("position = %+v, want nil on error", got)
			}
		})
	}
}
