package trip

import (
	"context"

	tripv1 "github.com/Vllad3/tripgo-avito/internal/generated/trip/v1"
	"github.com/Vllad3/tripgo-avito/internal/grpc/rpcerror"
	"github.com/Vllad3/tripgo-avito/internal/grpc/trip/addposition"
	"github.com/Vllad3/tripgo-avito/internal/grpc/trip/create"
	"github.com/Vllad3/tripgo-avito/internal/grpc/trip/finish"
	"github.com/Vllad3/tripgo-avito/internal/grpc/trip/get"
	"github.com/Vllad3/tripgo-avito/internal/grpc/trip/listpositions"
)

type Service struct {
	tripv1.UnimplementedTripServiceServer

	create        *create.Handler
	get           *get.Handler
	finish        *finish.Handler
	addPosition   *addposition.Handler
	listPositions *listpositions.Handler
}

func New(
	createHandler *create.Handler,
	getHandler *get.Handler,
	finishHandler *finish.Handler,
	addPositionHandler *addposition.Handler,
	listPositionsHandler *listpositions.Handler,
) *Service {
	return &Service{
		create:        createHandler,
		get:           getHandler,
		finish:        finishHandler,
		addPosition:   addPositionHandler,
		listPositions: listPositionsHandler,
	}
}

func (s *Service) CreateTrip(ctx context.Context, req *tripv1.CreateTripRequest) (*tripv1.Trip, error) {
	resp, err := s.create.Handle(ctx, req)
	return resp, rpcerror.FromError(err)
}

func (s *Service) GetTrip(ctx context.Context, req *tripv1.GetTripRequest) (*tripv1.Trip, error) {
	resp, err := s.get.Handle(ctx, req)
	return resp, rpcerror.FromError(err)
}

func (s *Service) FinishTrip(ctx context.Context, req *tripv1.FinishTripRequest) (*tripv1.Trip, error) {
	resp, err := s.finish.Handle(ctx, req)
	return resp, rpcerror.FromError(err)
}

func (s *Service) AddPosition(ctx context.Context, req *tripv1.AddPositionRequest) (*tripv1.Position, error) {
	resp, err := s.addPosition.Handle(ctx, req)
	return resp, rpcerror.FromError(err)
}

func (s *Service) ListPositions(
	ctx context.Context, req *tripv1.ListPositionsRequest,
) (*tripv1.ListPositionsResponse, error) {
	resp, err := s.listPositions.Handle(ctx, req)
	return resp, rpcerror.FromError(err)
}
