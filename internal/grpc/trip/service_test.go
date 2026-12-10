package trip_test

import (
	"context"
	"errors"
	"net"
	"testing"
	"time"

	"github.com/google/uuid"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/status"
	"google.golang.org/grpc/test/bufconn"
	"google.golang.org/protobuf/types/known/timestamppb"

	tripdomain "github.com/Vllad3/tripgo-avito/internal/domain/trip"
	tripv1 "github.com/Vllad3/tripgo-avito/internal/generated/trip/v1"
	"github.com/Vllad3/tripgo-avito/internal/grpc/trip"
	"github.com/Vllad3/tripgo-avito/internal/grpc/trip/addposition"
	"github.com/Vllad3/tripgo-avito/internal/grpc/trip/create"
	"github.com/Vllad3/tripgo-avito/internal/grpc/trip/finish"
	"github.com/Vllad3/tripgo-avito/internal/grpc/trip/get"
	"github.com/Vllad3/tripgo-avito/internal/grpc/trip/listpositions"
	createuc "github.com/Vllad3/tripgo-avito/internal/usecase/trip/create"
	positionsaveuc "github.com/Vllad3/tripgo-avito/internal/usecase/trip/position/save"
)

type createFake struct {
	result *tripdomain.Trip
	err    error
	input  createuc.Input
}

func (f *createFake) Execute(_ context.Context, in createuc.Input) (*tripdomain.Trip, error) {
	f.input = in
	return f.result, f.err
}

type getFake struct {
	result *tripdomain.Trip
	err    error
}

func (f *getFake) Execute(context.Context, uuid.UUID) (*tripdomain.Trip, error) {
	return f.result, f.err
}

type finishFake struct {
	result *tripdomain.Trip
	err    error
}

func (f *finishFake) Execute(context.Context, uuid.UUID) (*tripdomain.Trip, error) {
	return f.result, f.err
}

type saveFake struct {
	result *tripdomain.Position
	err    error
	input  positionsaveuc.Input
}

func (f *saveFake) Execute(_ context.Context, in positionsaveuc.Input) (*tripdomain.Position, error) {
	f.input = in
	return f.result, f.err
}

type listFake struct {
	result []tripdomain.Position
	err    error
}

func (f *listFake) Execute(context.Context, uuid.UUID) ([]tripdomain.Position, error) {
	return f.result, f.err
}

type testClient struct {
	client tripv1.TripServiceClient
	create *createFake
	get    *getFake
	finish *finishFake
	save   *saveFake
	list   *listFake
}

func newTestClient(t *testing.T) *testClient {
	t.Helper()

	fakes := &testClient{
		create: &createFake{},
		get:    &getFake{},
		finish: &finishFake{},
		save:   &saveFake{},
		list:   &listFake{},
	}
	service := trip.New(
		create.New(fakes.create),
		get.New(fakes.get),
		finish.New(fakes.finish),
		addposition.New(fakes.save),
		listpositions.New(fakes.list),
	)

	listener := bufconn.Listen(1024 * 1024)
	server := grpc.NewServer()
	tripv1.RegisterTripServiceServer(server, service)
	done := make(chan struct{})
	go func() {
		defer close(done)
		_ = server.Serve(listener)
	}()
	t.Cleanup(func() {
		server.GracefulStop()
		<-done
	})

	conn, err := grpc.NewClient(
		"passthrough:///bufnet",
		grpc.WithContextDialer(func(ctx context.Context, _ string) (net.Conn, error) {
			return listener.DialContext(ctx)
		}),
		grpc.WithTransportCredentials(insecure.NewCredentials()),
	)
	if err != nil {
		t.Fatalf("dial bufconn: %v", err)
	}
	t.Cleanup(func() { _ = conn.Close() })

	fakes.client = tripv1.NewTripServiceClient(conn)
	return fakes
}

func sampleTrip() *tripdomain.Trip {
	finished := time.Date(2026, 8, 24, 12, 18, 0, 0, time.UTC)
	return &tripdomain.Trip{
		ID:         uuid.New(),
		UserID:     uuid.New(),
		DriverID:   uuid.New(),
		Start:      tripdomain.Point{Latitude: 59.9398, Longitude: 30.3146},
		End:        tripdomain.Point{Latitude: 59.9290, Longitude: 30.3626},
		Price:      1450,
		Status:     tripdomain.StatusCompleted,
		StartedAt:  time.Date(2026, 8, 24, 12, 0, 0, 0, time.UTC),
		FinishedAt: &finished,
	}
}

func samplePosition() *tripdomain.Position {
	return &tripdomain.Position{
		ID:         7,
		TripID:     uuid.New(),
		Point:      tripdomain.Point{Latitude: 59.94, Longitude: 30.31},
		RecordedAt: time.Date(2026, 8, 24, 12, 5, 0, 0, time.UTC),
	}
}

func TestCreateTrip_Success(t *testing.T) {
	tc := newTestClient(t)
	want := sampleTrip()
	tc.create.result = want
	userID := uuid.New()
	driverID := uuid.New()

	got, err := tc.client.CreateTrip(context.Background(), &tripv1.CreateTripRequest{
		UserId:     userID.String(),
		DriverId:   driverID.String(),
		StartPoint: &tripv1.Coordinates{Latitude: 59.9398, Longitude: 30.3146},
		EndPoint:   &tripv1.Coordinates{Latitude: 59.9290, Longitude: 30.3626},
		Price:      1450,
	})
	if err != nil {
		t.Fatalf("create trip: %v", err)
	}
	if got.GetId() != want.ID.String() {
		t.Errorf("id = %q, want %s", got.GetId(), want.ID)
	}
	if tc.create.input.UserID != userID || tc.create.input.DriverID != driverID || tc.create.input.Price != 1450 {
		t.Errorf("input = %+v", tc.create.input)
	}
}

func TestGetTrip_Success(t *testing.T) {
	tc := newTestClient(t)
	want := sampleTrip()
	tc.get.result = want

	got, err := tc.client.GetTrip(context.Background(), &tripv1.GetTripRequest{TripId: want.ID.String()})
	if err != nil {
		t.Fatalf("get trip: %v", err)
	}
	if got.GetId() != want.ID.String() || got.GetStatus() != tripv1.TripStatus_TRIP_STATUS_COMPLETED {
		t.Errorf("trip = %v", got)
	}
}

func TestFinishTrip_Success(t *testing.T) {
	tc := newTestClient(t)
	want := sampleTrip()
	tc.finish.result = want

	got, err := tc.client.FinishTrip(context.Background(), &tripv1.FinishTripRequest{TripId: want.ID.String()})
	if err != nil {
		t.Fatalf("finish trip: %v", err)
	}
	if got.GetFinishedAt() == nil || got.GetStatus() != tripv1.TripStatus_TRIP_STATUS_COMPLETED {
		t.Errorf("trip = %v", got)
	}
}

func TestAddPosition_Success(t *testing.T) {
	tc := newTestClient(t)
	want := samplePosition()
	tc.save.result = want
	tripID := uuid.New()

	got, err := tc.client.AddPosition(context.Background(), &tripv1.AddPositionRequest{
		TripId:      tripID.String(),
		Coordinates: &tripv1.Coordinates{Latitude: 59.94, Longitude: 30.31},
		RecordedAt:  timestamppb.New(want.RecordedAt),
	})
	if err != nil {
		t.Fatalf("add position: %v", err)
	}
	if got.GetId() != want.ID {
		t.Errorf("position = %v", got)
	}
	if tc.save.input.TripID != tripID || tc.save.input.Point.Latitude != 59.94 {
		t.Errorf("input = %+v", tc.save.input)
	}
}

func TestListPositions_Success(t *testing.T) {
	tc := newTestClient(t)
	first, second := samplePosition(), samplePosition()
	tc.list.result = []tripdomain.Position{*first, *second}

	got, err := tc.client.ListPositions(context.Background(), &tripv1.ListPositionsRequest{TripId: uuid.NewString()})
	if err != nil {
		t.Fatalf("list positions: %v", err)
	}
	if len(got.GetPositions()) != 2 {
		t.Fatalf("positions = %d, want 2", len(got.GetPositions()))
	}
	if got.GetPositions()[1].GetId() != second.ID {
		t.Errorf("second position = %v", got.GetPositions()[1])
	}
}

func TestMethods_ErrorMapping(t *testing.T) {
	domainErrors := []struct {
		name string
		err  error
		code codes.Code
	}{
		{name: "validation", err: &tripdomain.ValidationError{Field: "price", Message: "must be >= 0"}, code: codes.InvalidArgument},
		{name: "not found", err: tripdomain.ErrTripNotFound, code: codes.NotFound},
		{name: "completed", err: tripdomain.ErrTripCompleted, code: codes.FailedPrecondition},
		{name: "driver busy", err: tripdomain.ErrDriverBusy, code: codes.AlreadyExists},
		{name: "internal", err: errors.New("database is down"), code: codes.Internal},
	}

	methods := []struct {
		name string
		call func(*testClient) error
		set  func(*testClient, error)
	}{
		{
			name: "CreateTrip",
			call: func(tc *testClient) error {
				_, err := tc.client.CreateTrip(context.Background(), &tripv1.CreateTripRequest{
					UserId:     uuid.NewString(),
					DriverId:   uuid.NewString(),
					StartPoint: &tripv1.Coordinates{},
					EndPoint:   &tripv1.Coordinates{},
				})
				return err
			},
			set: func(tc *testClient, err error) { tc.create.err = err },
		},
		{
			name: "GetTrip",
			call: func(tc *testClient) error {
				_, err := tc.client.GetTrip(context.Background(), &tripv1.GetTripRequest{TripId: uuid.NewString()})
				return err
			},
			set: func(tc *testClient, err error) { tc.get.err = err },
		},
		{
			name: "FinishTrip",
			call: func(tc *testClient) error {
				_, err := tc.client.FinishTrip(context.Background(), &tripv1.FinishTripRequest{TripId: uuid.NewString()})
				return err
			},
			set: func(tc *testClient, err error) { tc.finish.err = err },
		},
		{
			name: "AddPosition",
			call: func(tc *testClient) error {
				_, err := tc.client.AddPosition(context.Background(), &tripv1.AddPositionRequest{
					TripId:      uuid.NewString(),
					Coordinates: &tripv1.Coordinates{},
					RecordedAt:  timestamppb.Now(),
				})
				return err
			},
			set: func(tc *testClient, err error) { tc.save.err = err },
		},
		{
			name: "ListPositions",
			call: func(tc *testClient) error {
				_, err := tc.client.ListPositions(context.Background(), &tripv1.ListPositionsRequest{TripId: uuid.NewString()})
				return err
			},
			set: func(tc *testClient, err error) { tc.list.err = err },
		},
	}

	for _, method := range methods {
		for _, domainErr := range domainErrors {
			t.Run(method.name+"/"+domainErr.name, func(t *testing.T) {
				tc := newTestClient(t)
				method.set(tc, domainErr.err)

				err := method.call(tc)
				if status.Code(err) != domainErr.code {
					t.Fatalf("code = %v, want %v (error %v)", status.Code(err), domainErr.code, err)
				}
			})
		}
	}
}

func TestMethods_InvalidUUID(t *testing.T) {
	const invalidUUID = "bad"
	tc := newTestClient(t)

	calls := map[string]func() error{
		"GetTrip": func() error {
			_, err := tc.client.GetTrip(context.Background(), &tripv1.GetTripRequest{TripId: invalidUUID})
			return err
		},
		"FinishTrip": func() error {
			_, err := tc.client.FinishTrip(context.Background(), &tripv1.FinishTripRequest{TripId: invalidUUID})
			return err
		},
		"AddPosition": func() error {
			_, err := tc.client.AddPosition(context.Background(), &tripv1.AddPositionRequest{
				TripId:      invalidUUID,
				Coordinates: &tripv1.Coordinates{},
				RecordedAt:  timestamppb.Now(),
			})
			return err
		},
		"ListPositions": func() error {
			_, err := tc.client.ListPositions(context.Background(), &tripv1.ListPositionsRequest{TripId: invalidUUID})
			return err
		},
	}

	for name, call := range calls {
		t.Run(name, func(t *testing.T) {
			if code := status.Code(call()); code != codes.InvalidArgument {
				t.Fatalf("code = %v, want InvalidArgument", code)
			}
		})
	}
}
