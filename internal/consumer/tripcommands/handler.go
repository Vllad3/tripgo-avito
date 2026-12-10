package tripcommands

import (
	"context"
	"errors"

	"github.com/google/uuid"

	createuc "github.com/Vllad3/tripgo-avito/internal/usecase/trip/create"
)

var errDuplicateCommand = errors.New("duplicate command")

type Handler struct {
	commands commandRepository
	tx       txManager
	create   createUseCase
	newID    func() uuid.UUID
}

func NewHandler(
	commands commandRepository,
	tx txManager,
	create createUseCase,
	newID func() uuid.UUID,
) *Handler {
	if newID == nil {
		newID = uuid.New
	}
	return &Handler{commands: commands, tx: tx, create: create, newID: newID}
}

func (h *Handler) Handle(ctx context.Context, command Command) (string, error) {
	tripID := h.newID()

	err := h.tx.Do(ctx, func(ctx context.Context) error {
		claimed, err := h.commands.ClaimCommand(ctx, command.CommandID, tripID)
		if err != nil {
			return err
		}
		if !claimed {
			return errDuplicateCommand
		}

		_, err = h.create.ExecuteWithID(ctx, tripID, createuc.Input{
			UserID:   command.UserID,
			DriverID: command.DriverID,
			Start:    command.StartPoint,
			End:      command.EndPoint,
			Price:    command.Price,
		})
		return err
	})
	if errors.Is(err, errDuplicateCommand) {
		return "duplicate", nil
	}
	if err != nil {
		return "", err
	}

	return "ok", nil
}
