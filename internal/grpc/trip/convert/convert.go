package convert

import (
	"time"

	"github.com/google/uuid"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/Vllad3/tripgo-avito/internal/domain/trip"
	tripv1 "github.com/Vllad3/tripgo-avito/internal/generated/trip/v1"
	createuc "github.com/Vllad3/tripgo-avito/internal/usecase/trip/create"
	positionsaveuc "github.com/Vllad3/tripgo-avito/internal/usecase/trip/position/save"
)

func TripToProto(t *trip.Trip) *tripv1.Trip {
	if t == nil {
		return nil
	}

	result := &tripv1.Trip{
		Id:             t.ID.String(),
		UserId:         t.UserID.String(),
		DriverId:       t.DriverID.String(),
		StartPoint:     coordinatesToProto(t.Start),
		EndPoint:       coordinatesToProto(t.End),
		Price:          t.Price,
		Status:         statusToProto(t.Status),
		StartedAt:      TimeToProto(&t.StartedAt),
		FinishedAt:     TimeToProto(t.FinishedAt),
		LastPositionAt: TimeToProto(t.LastPositionAt),
	}
	return result
}

func PositionToProto(p trip.Position) *tripv1.Position {
	return &tripv1.Position{
		Id:          p.ID,
		TripId:      p.TripID.String(),
		Coordinates: coordinatesToProto(p.Point),
		RecordedAt:  TimeToProto(&p.RecordedAt),
	}
}

func PositionsToProto(positions []trip.Position) []*tripv1.Position {
	result := make([]*tripv1.Position, 0, len(positions))
	for _, p := range positions {
		result = append(result, PositionToProto(p))
	}
	return result
}

func CreateTripInput(req *tripv1.CreateTripRequest) (createuc.Input, error) {
	userID, err := UUIDFromProto("user_id", req.GetUserId())
	if err != nil {
		return createuc.Input{}, err
	}
	driverID, err := UUIDFromProto("driver_id", req.GetDriverId())
	if err != nil {
		return createuc.Input{}, err
	}
	start, err := coordinatesFromProto("start_point", req.GetStartPoint())
	if err != nil {
		return createuc.Input{}, err
	}
	end, err := coordinatesFromProto("end_point", req.GetEndPoint())
	if err != nil {
		return createuc.Input{}, err
	}

	return createuc.Input{
		UserID:   userID,
		DriverID: driverID,
		Start:    start,
		End:      end,
		Price:    req.GetPrice(),
	}, nil
}

func AddPositionInput(req *tripv1.AddPositionRequest) (positionsaveuc.Input, error) {
	tripID, err := UUIDFromProto("trip_id", req.GetTripId())
	if err != nil {
		return positionsaveuc.Input{}, err
	}
	point, err := coordinatesFromProto("coordinates", req.GetCoordinates())
	if err != nil {
		return positionsaveuc.Input{}, err
	}
	recordedAt, err := TimeFromProto("recorded_at", req.GetRecordedAt())
	if err != nil {
		return positionsaveuc.Input{}, err
	}

	return positionsaveuc.Input{
		TripID:     tripID,
		Point:      point,
		RecordedAt: recordedAt,
	}, nil
}

func ListPositionsInput(req *tripv1.ListPositionsRequest) (uuid.UUID, error) {
	return UUIDFromProto("trip_id", req.GetTripId())
}

func UUIDFromProto(field, value string) (uuid.UUID, error) {
	id, err := uuid.Parse(value)
	if err != nil {
		return uuid.Nil, &trip.ValidationError{Field: field, Message: "must be a valid UUID"}
	}
	return id, nil
}

func TimeFromProto(field string, value *timestamppb.Timestamp) (time.Time, error) {
	if value == nil {
		return time.Time{}, nil
	}
	if err := value.CheckValid(); err != nil {
		return time.Time{}, &trip.ValidationError{Field: field, Message: "must be a valid timestamp"}
	}
	return value.AsTime().UTC(), nil
}

func TimeToProto(value *time.Time) *timestamppb.Timestamp {
	if value == nil || value.IsZero() {
		return nil
	}
	return timestamppb.New(value.UTC())
}

func coordinatesFromProto(field string, value *tripv1.Coordinates) (trip.Point, error) {
	if value == nil {
		return trip.Point{}, &trip.ValidationError{Field: field, Message: "must not be empty"}
	}
	return trip.Point{Latitude: value.GetLatitude(), Longitude: value.GetLongitude()}, nil
}

func coordinatesToProto(point trip.Point) *tripv1.Coordinates {
	return &tripv1.Coordinates{Latitude: point.Latitude, Longitude: point.Longitude}
}

func statusToProto(status trip.Status) tripv1.TripStatus {
	switch status {
	case trip.StatusActive:
		return tripv1.TripStatus_TRIP_STATUS_ACTIVE
	case trip.StatusCompleted:
		return tripv1.TripStatus_TRIP_STATUS_COMPLETED
	default:
		return tripv1.TripStatus_TRIP_STATUS_UNSPECIFIED
	}
}
