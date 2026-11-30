package dto

import (
	"time"

	"github.com/Vllad3/tripgo-avito/internal/domain/trip"
	api "github.com/Vllad3/tripgo-avito/internal/generated"
)

func ToAPI(t *trip.Trip) api.Trip {
	return api.Trip{
		Id:             t.ID,
		UserId:         t.UserID,
		DriverId:       t.DriverID,
		StartPoint:     api.Coordinates{Latitude: t.Start.Latitude, Longitude: t.Start.Longitude},
		EndPoint:       api.Coordinates{Latitude: t.End.Latitude, Longitude: t.End.Longitude},
		Price:          t.Price,
		Status:         api.TripStatus(t.Status),
		StartedAt:      t.StartedAt.UTC(),
		FinishedAt:     utcPtr(t.FinishedAt),
		LastPositionAt: utcPtr(t.LastPositionAt),
	}
}

func ToAPIPosition(p trip.Position) api.TripPosition {
	return api.TripPosition{
		Id:     p.ID,
		TripId: p.TripID,
		Coordinates: api.Coordinates{
			Latitude:  p.Point.Latitude,
			Longitude: p.Point.Longitude,
		},
		RecordedAt: p.RecordedAt.UTC(),
	}
}

func ToAPIPositions(positions []trip.Position) api.TripPositionsResponse {
	result := make([]api.TripPosition, 0, len(positions))
	for _, p := range positions {
		result = append(result, ToAPIPosition(p))
	}
	return api.TripPositionsResponse{Positions: result}
}

func utcPtr(t *time.Time) *time.Time {
	if t == nil {
		return nil
	}
	u := t.UTC()
	return &u
}
