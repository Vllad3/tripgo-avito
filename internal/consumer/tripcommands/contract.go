package tripcommands

import (
	"context"
	"log/slog"
	"time"

	"github.com/google/uuid"

	"github.com/Vllad3/tripgo-avito/internal/domain/trip"
	"github.com/Vllad3/tripgo-avito/internal/infra/kafka"
	createuc "github.com/Vllad3/tripgo-avito/internal/usecase/trip/create"
)

type commandRepository interface {
	ClaimCommand(ctx context.Context, commandID, tripID uuid.UUID) (bool, error)
}

type txManager interface {
	Do(ctx context.Context, fn func(ctx context.Context) error) error
}

type createUseCase interface {
	ExecuteWithID(ctx context.Context, id uuid.UUID, in createuc.Input) (*trip.Trip, error)
}

type messageConsumer interface {
	Poll(ctx context.Context) ([]kafka.Message, error)
	Commit(ctx context.Context, messages []kafka.Message) error
	AllowRebalance()
	Lag(ctx context.Context) (int64, error)
	Close()
}

type deadLetterPublisher interface {
	Publish(ctx context.Context, msg kafka.Message) error
}

type commandHandler interface {
	Handle(ctx context.Context, command Command) (string, error)
}

type metrics interface {
	CommandConsumed(ctx context.Context, result string)
	ConsumerLag(ctx context.Context, lag int64)
}

type Config struct {
	Topic           string
	DeadLetterTopic string
	Workers         int
	ProcessTimeout  time.Duration
}

type Options struct {
	Log     *slog.Logger
	Metrics metrics
	Now     func() time.Time
}
