package create

import (
	"context"

	tripv1 "github.com/Vllad3/tripgo-avito/internal/generated/trip/v1"
	"github.com/Vllad3/tripgo-avito/internal/grpc/trip/convert"
)

type Handler struct {
	uc useCase
}

func New(uc useCase) *Handler {
	return &Handler{uc: uc}
}

func (h *Handler) Handle(ctx context.Context, req *tripv1.CreateTripRequest) (*tripv1.Trip, error) {
	input, err := convert.CreateTripInput(req)
	if err != nil {
		return nil, err
	}

	created, err := h.uc.Execute(ctx, input)
	if err != nil {
		return nil, err
	}

	return convert.TripToProto(created), nil
}
