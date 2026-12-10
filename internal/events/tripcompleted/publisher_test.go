package tripcompleted_test

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/Vllad3/tripgo-avito/internal/domain/trip"
	"github.com/Vllad3/tripgo-avito/internal/events/tripcompleted"
	"github.com/Vllad3/tripgo-avito/internal/infra/kafka"
)

const (
	eventsTopic    = "trip.events.v1"
	completedEvent = "trip.completed"
)

type fakeProducer struct {
	message kafka.Message
	err     error
}

func (p *fakeProducer) Publish(_ context.Context, msg kafka.Message) error {
	p.message = msg
	return p.err
}

type fakeMetrics struct {
	destination string
	eventType   string
	result      string
}

func (m *fakeMetrics) Publish(_ context.Context, destination, eventType, result string, _ time.Duration) {
	m.destination = destination
	m.eventType = eventType
	m.result = result
}

func completedTrip() *trip.Trip {
	finished := time.Date(2026, 8, 24, 12, 18, 0, 0, time.UTC)
	return &trip.Trip{
		ID:         uuid.MustParse("1f0a9c62-4a1c-4f2e-9d33-2a4bb0f0b111"),
		UserID:     uuid.MustParse("5cb72c04-7650-45c9-a79b-bcdba0631e0c"),
		DriverID:   uuid.MustParse("8860b315-ec86-42eb-a17c-7c163d721ff5"),
		Price:      1450,
		Status:     trip.StatusCompleted,
		StartedAt:  time.Date(2026, 8, 24, 12, 0, 0, 0, time.UTC),
		FinishedAt: &finished,
	}
}

func newPublisher(producer *fakeProducer, metrics *fakeMetrics, now time.Time, eventID uuid.UUID) *tripcompleted.Publisher {
	return tripcompleted.NewPublisher(
		producer,
		eventsTopic,
		slog.New(slog.NewTextHandler(io.Discard, nil)),
		metrics,
		func() time.Time { return now },
		func() uuid.UUID { return eventID },
	)
}

func TestPublisher_Publish(t *testing.T) {
	producer := &fakeProducer{}
	metrics := &fakeMetrics{}
	eventID := uuid.New()
	now := time.Date(2026, 8, 24, 12, 18, 0, 0, time.UTC)
	publisher := newPublisher(producer, metrics, now, eventID)
	completed := completedTrip()

	if err := publisher.Publish(context.Background(), completed); err != nil {
		t.Fatalf("publish: %v", err)
	}

	if producer.message.Topic != eventsTopic {
		t.Errorf("topic = %q", producer.message.Topic)
	}
	if string(producer.message.Key) != completed.ID.String() {
		t.Errorf("key = %q, want %s", producer.message.Key, completed.ID)
	}
	if metrics.result != "ok" || metrics.eventType != completedEvent || metrics.destination != eventsTopic {
		t.Errorf("metrics = %+v", metrics)
	}

	headers := headerMap(producer.message.Headers)
	if headers["event_type"] != completedEvent {
		t.Errorf("event_type = %q", headers["event_type"])
	}
	if headers["event_id"] != eventID.String() {
		t.Errorf("event_id = %q", headers["event_id"])
	}
	if headers["content-type"] != "application/json" {
		t.Errorf("content-type = %q", headers["content-type"])
	}

	var event tripcompleted.Event
	if err := json.Unmarshal(producer.message.Value, &event); err != nil {
		t.Fatalf("decode event: %v", err)
	}
	if event.EventID != eventID.String() || event.EventType != completedEvent {
		t.Errorf("event = %+v", event)
	}
	if event.TripID != completed.ID.String() || event.UserID != completed.UserID.String() || event.DriverID != completed.DriverID.String() {
		t.Errorf("event ids = %+v", event)
	}
	if event.Price != completed.Price {
		t.Errorf("price = %d", event.Price)
	}
	if event.StartedAt != "2026-08-24T12:00:00Z" || event.FinishedAt != "2026-08-24T12:18:00Z" {
		t.Errorf("times = %q/%q", event.StartedAt, event.FinishedAt)
	}
	if event.OccurredAt != "2026-08-24T12:18:00Z" {
		t.Errorf("occurred_at = %q", event.OccurredAt)
	}
}

func TestPublisher_PublishError(t *testing.T) {
	producer := &fakeProducer{err: errors.New("broker is down")}
	metrics := &fakeMetrics{}
	publisher := newPublisher(producer, metrics, time.Now(), uuid.New())

	err := publisher.Publish(context.Background(), completedTrip())
	if err == nil {
		t.Fatal("expected publish error")
	}
	if metrics.result != "error" {
		t.Errorf("metric result = %q, want error", metrics.result)
	}
}

func TestFinishUseCase_PublishErrorDoesNotFailFinish(t *testing.T) {
	producer := &fakeProducer{err: errors.New("broker is down")}
	publisher := newPublisher(producer, &fakeMetrics{}, time.Now(), uuid.New())
	completed := completedTrip()

	useCase := tripcompleted.NewFinishUseCase(finishFake{trip: completed}, publisher)
	got, err := useCase.Execute(context.Background(), completed.ID)
	if err != nil {
		t.Fatalf("finish: %v", err)
	}
	if got != completed {
		t.Errorf("result = %v, want completed trip", got)
	}
}

type finishFake struct {
	trip *trip.Trip
	err  error
}

func (f finishFake) Execute(context.Context, uuid.UUID) (*trip.Trip, error) {
	return f.trip, f.err
}

func headerMap(headers []kafka.Header) map[string]string {
	result := make(map[string]string, len(headers))
	for _, header := range headers {
		result[header.Key] = string(header.Value)
	}
	return result
}
