package addposition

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

func (h *Handler) Handle(ctx context.Context, req *tripv1.AddPositionRequest) (*tripv1.Position, error) {
	input, err := convert.AddPositionInput(req)
	if err != nil {
		return nil, err
	}

	saved, err := h.uc.Execute(ctx, input)
	if err != nil {
		return nil, err
	}

	return convert.PositionToProto(*saved), nil
}
