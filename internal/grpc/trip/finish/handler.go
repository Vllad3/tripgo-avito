package finish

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

func (h *Handler) Handle(ctx context.Context, req *tripv1.FinishTripRequest) (*tripv1.Trip, error) {
	tripID, err := convert.UUIDFromProto("trip_id", req.GetTripId())
	if err != nil {
		return nil, err
	}

	finished, err := h.uc.Execute(ctx, tripID)
	if err != nil {
		return nil, err
	}

	return convert.TripToProto(finished), nil
}
