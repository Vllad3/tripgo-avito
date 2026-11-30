package save

import (
	"context"

	"github.com/Vllad3/tripgo-avito/internal/domain/trip"
	saveuc "github.com/Vllad3/tripgo-avito/internal/usecase/trip/position/save"
)

//go:generate go tool mockgen -source ${GOFILE} -destination mocks_test.go -package ${GOPACKAGE}_test

type useCase interface {
	Execute(ctx context.Context, in saveuc.Input) (*trip.Position, error)
}
