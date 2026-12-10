package tripcompleted

import (
	"context"

	"github.com/google/uuid"

	"github.com/Vllad3/tripgo-avito/internal/domain/trip"
)

type FinishUseCase struct {
	next      finishUseCase
	publisher *Publisher
}

func NewFinishUseCase(next finishUseCase, publisher *Publisher) *FinishUseCase {
	return &FinishUseCase{next: next, publisher: publisher}
}

func (u *FinishUseCase) Execute(ctx context.Context, id uuid.UUID) (*trip.Trip, error) {
	completed, err := u.next.Execute(ctx, id)
	if err != nil {
		return nil, err
	}

	_ = u.publisher.Publish(ctx, completed)
	return completed, nil
}
