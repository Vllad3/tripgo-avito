package convert_test

import (
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/Vllad3/tripgo-avito/internal/domain/trip"
	tripv1 "github.com/Vllad3/tripgo-avito/internal/generated/trip/v1"
	"github.com/Vllad3/tripgo-avito/internal/grpc/trip/convert"
)

func TestTripToProto(t *testing.T) {
	finished := time.Date(2026, 8, 24, 12, 18, 0, 0, time.UTC)
	lastPosition := time.Date(2026, 8, 24, 12, 17, 0, 0, time.UTC)
	started := time.Date(2026, 8, 24, 12, 0, 0, 0, time.UTC)
	tr := &trip.Trip{
		ID:             uuid.New(),
		UserID:         uuid.New(),
		DriverID:       uuid.New(),
		Start:          trip.Point{Latitude: 59.9398, Longitude: 30.3146},
		End:            trip.Point{Latitude: 59.9290, Longitude: 30.3626},
		Price:          1450,
		Status:         trip.StatusCompleted,
		StartedAt:      started,
		FinishedAt:     &finished,
		LastPositionAt: &lastPosition,
	}

	got := convert.TripToProto(tr)
	if got.GetId() != tr.ID.String() || got.GetUserId() != tr.UserID.String() || got.GetDriverId() != tr.DriverID.String() {
		t.Errorf("ids = %q/%q/%q", got.GetId(), got.GetUserId(), got.GetDriverId())
	}
	if got.GetStartPoint().GetLatitude() != tr.Start.Latitude || got.GetEndPoint().GetLongitude() != tr.End.Longitude {
		t.Errorf("points = %v/%v", got.GetStartPoint(), got.GetEndPoint())
	}
	if got.GetPrice() != tr.Price || got.GetStatus() != tripv1.TripStatus_TRIP_STATUS_COMPLETED {
		t.Errorf("price/status = %d/%v", got.GetPrice(), got.GetStatus())
	}
	if !got.GetStartedAt().AsTime().Equal(started) || !got.GetFinishedAt().AsTime().Equal(finished) {
		t.Errorf("times = %v/%v", got.GetStartedAt(), got.GetFinishedAt())
	}
	if !got.GetLastPositionAt().AsTime().Equal(lastPosition) {
		t.Errorf("last_position_at = %v", got.GetLastPositionAt())
	}
}

func TestTripToProto_NilAndZeroTimes(t *testing.T) {
	tr := &trip.Trip{
		ID:        uuid.New(),
		UserID:    uuid.New(),
		DriverID:  uuid.New(),
		Status:    trip.StatusActive,
		StartedAt: time.Time{},
	}

	got := convert.TripToProto(tr)
	if got.GetFinishedAt() != nil {
		t.Errorf("finished_at = %v, want nil", got.GetFinishedAt())
	}
	if got.GetLastPositionAt() != nil {
		t.Errorf("last_position_at = %v, want nil", got.GetLastPositionAt())
	}
	if got.GetStartedAt() != nil {
		t.Errorf("zero started_at = %v, want nil", got.GetStartedAt())
	}
	if got.GetStatus() != tripv1.TripStatus_TRIP_STATUS_ACTIVE {
		t.Errorf("status = %v", got.GetStatus())
	}
	if convert.TripToProto(nil) != nil {
		t.Error("nil trip must stay nil")
	}
}

func TestPositionToProto(t *testing.T) {
	recorded := time.Date(2026, 8, 24, 12, 5, 0, 0, time.UTC)
	position := trip.Position{
		ID:         42,
		TripID:     uuid.New(),
		Point:      trip.Point{Latitude: 59.94, Longitude: 30.31},
		RecordedAt: recorded,
	}

	got := convert.PositionToProto(position)
	if got.GetId() != position.ID || got.GetTripId() != position.TripID.String() {
		t.Errorf("ids = %d/%q", got.GetId(), got.GetTripId())
	}
	if !got.GetRecordedAt().AsTime().Equal(recorded) {
		t.Errorf("recorded_at = %v", got.GetRecordedAt())
	}
	if got.GetCoordinates().GetLatitude() != position.Point.Latitude {
		t.Errorf("coordinates = %v", got.GetCoordinates())
	}
}

func TestTimeConversions_NilAndZero(t *testing.T) {
	if got := convert.TimeToProto(nil); got != nil {
		t.Errorf("nil time = %v, want nil", got)
	}
	zero := time.Time{}
	if got := convert.TimeToProto(&zero); got != nil {
		t.Errorf("zero time = %v, want nil", got)
	}

	got, err := convert.TimeFromProto("recorded_at", nil)
	if err != nil {
		t.Fatalf("nil timestamp: %v", err)
	}
	if !got.IsZero() {
		t.Errorf("nil timestamp = %v, want zero", got)
	}

	got, err = convert.TimeFromProto("recorded_at", timestamppb.New(zero))
	if err != nil {
		t.Fatalf("zero timestamp: %v", err)
	}
	if !got.IsZero() {
		t.Errorf("zero timestamp = %v, want zero", got)
	}
}

func TestTimeFromProto_Invalid(t *testing.T) {
	_, err := convert.TimeFromProto("recorded_at", &timestamppb.Timestamp{Seconds: 253402300800})
	if err == nil {
		t.Fatal("expected validation error")
	}
	var validationErr *trip.ValidationError
	if !errors.As(err, &validationErr) {
		t.Fatalf("error = %v, want ValidationError", err)
	}
}

func TestCreateTripInput_Validation(t *testing.T) {
	validID := uuid.NewString()
	point := &tripv1.Coordinates{Latitude: 59.9, Longitude: 30.3}

	tests := []struct {
		name string
		req  *tripv1.CreateTripRequest
	}{
		{name: "invalid user", req: &tripv1.CreateTripRequest{UserId: "bad", DriverId: validID, StartPoint: point, EndPoint: point}},
		{name: "nil start", req: &tripv1.CreateTripRequest{UserId: validID, DriverId: validID, EndPoint: point}},
		{name: "nil end", req: &tripv1.CreateTripRequest{UserId: validID, DriverId: validID, StartPoint: point}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if _, err := convert.CreateTripInput(tt.req); err == nil {
				t.Fatal("expected validation error")
			}
		})
	}
}

func TestAddPositionInput_Validation(t *testing.T) {
	req := &tripv1.AddPositionRequest{
		TripId:      uuid.NewString(),
		Coordinates: &tripv1.Coordinates{Latitude: 59.9, Longitude: 30.3},
	}
	if _, err := convert.AddPositionInput(req); err != nil {
		t.Fatalf("valid request: %v", err)
	}

	req.TripId = "bad"
	if _, err := convert.AddPositionInput(req); err == nil {
		t.Fatal("expected invalid trip id")
	}
}
