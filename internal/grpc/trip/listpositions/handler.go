package listpositions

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

func (h *Handler) Handle(ctx context.Context, req *tripv1.ListPositionsRequest) (*tripv1.ListPositionsResponse, error) {
	tripID, err := convert.ListPositionsInput(req)
	if err != nil {
		return nil, err
	}

	positions, err := h.uc.Execute(ctx, tripID)
	if err != nil {
		return nil, err
	}

	return &tripv1.ListPositionsResponse{Positions: convert.PositionsToProto(positions)}, nil
}
