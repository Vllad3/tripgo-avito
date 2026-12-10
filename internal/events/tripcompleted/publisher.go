package tripcompleted

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"time"

	"github.com/google/uuid"

	"github.com/Vllad3/tripgo-avito/internal/domain/trip"
	"github.com/Vllad3/tripgo-avito/internal/infra/kafka"
)

const (
	eventType   = "trip.completed"
	contentType = "application/json"
)

type Event struct {
	EventID    string `json:"event_id"`
	EventType  string `json:"event_type"`
	TripID     string `json:"trip_id"`
	UserID     string `json:"user_id"`
	DriverID   string `json:"driver_id"`
	Price      int64  `json:"price"`
	StartedAt  string `json:"started_at"`
	FinishedAt string `json:"finished_at"`
	OccurredAt string `json:"occurred_at"`
}

type Publisher struct {
	producer producer
	topic    string
	log      *slog.Logger
	metrics  metrics
	now      func() time.Time
	newID    func() uuid.UUID
}

func NewPublisher(
	producer producer,
	topic string,
	log *slog.Logger,
	metrics metrics,
	now func() time.Time,
	newID func() uuid.UUID,
) *Publisher {
	return &Publisher{
		producer: producer,
		topic:    topic,
		log:      log,
		metrics:  metrics,
		now:      now,
		newID:    newID,
	}
}

func (p *Publisher) Publish(ctx context.Context, completed *trip.Trip) error {
	event := p.newEvent(completed)
	payload, err := json.Marshal(event)
	if err != nil {
		p.log.ErrorContext(ctx, "failed to encode trip completed event",
			slog.String("trip_id", completed.ID.String()),
			slog.Any("error", err))
		p.metrics.Publish(ctx, p.topic, eventType, "error", 0)
		return fmt.Errorf("encode trip completed event: %w", err)
	}

	started := time.Now()
	err = p.producer.Publish(ctx, kafka.Message{
		Topic: p.topic,
		Key:   []byte(completed.ID.String()),
		Value: payload,
		Headers: []kafka.Header{
			{Key: "event_type", Value: []byte(eventType)},
			{Key: "event_id", Value: []byte(event.EventID)},
			{Key: "content-type", Value: []byte(contentType)},
		},
	})
	duration := time.Since(started)

	result := "ok"
	if err != nil {
		result = "error"
		p.log.ErrorContext(ctx, "failed to publish trip completed event",
			slog.String("trip_id", completed.ID.String()),
			slog.String("topic", p.topic),
			slog.Any("error", err))
	}
	p.metrics.Publish(ctx, p.topic, eventType, result, duration)

	if err != nil {
		return fmt.Errorf("publish trip completed event: %w", err)
	}
	return nil
}

func (p *Publisher) newEvent(completed *trip.Trip) Event {
	now := p.now().UTC()
	return Event{
		EventID:    p.newID().String(),
		EventType:  eventType,
		TripID:     completed.ID.String(),
		UserID:     completed.UserID.String(),
		DriverID:   completed.DriverID.String(),
		Price:      completed.Price,
		StartedAt:  formatTime(&completed.StartedAt),
		FinishedAt: formatTime(completed.FinishedAt),
		OccurredAt: formatTime(&now),
	}
}

func formatTime(value *time.Time) string {
	if value == nil || value.IsZero() {
		return ""
	}
	return value.UTC().Format(time.RFC3339)
}
