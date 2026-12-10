//go:build integration

package tripcompleted_test

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/Vllad3/tripgo-avito/internal/domain/trip"
	"github.com/Vllad3/tripgo-avito/internal/events/tripcompleted"
	"github.com/Vllad3/tripgo-avito/internal/infra/kafka"
)

func TestIntegration_ProducerPublishesTripCompletedToRealTopic(t *testing.T) {
	brokers := integrationBrokers(t)
	topic := os.Getenv("TRIP_EVENTS_TOPIC")
	if topic == "" {
		t.Fatal("TRIP_EVENTS_TOPIC is not set: run `tripgoctl connect`")
	}

	producer, err := kafka.NewProducer(brokers, 10*time.Second)
	if err != nil {
		t.Fatalf("create producer: %v", err)
	}
	t.Cleanup(producer.Close)

	consumer, err := kafka.NewConsumer(
		brokers,
		fmt.Sprintf("trip-service-it-events-%d", time.Now().UnixNano()),
		topic,
		10*time.Second,
	)
	if err != nil {
		t.Fatalf("create consumer: %v", err)
	}
	t.Cleanup(consumer.Close)

	completed := &trip.Trip{
		ID:         uuid.New(),
		UserID:     uuid.New(),
		DriverID:   uuid.New(),
		Start:      trip.Point{Latitude: 59.9398, Longitude: 30.3146},
		End:        trip.Point{Latitude: 59.9290, Longitude: 30.3626},
		Price:      1450,
		Status:     trip.StatusCompleted,
		StartedAt:  time.Now().UTC().Add(-10 * time.Minute).Truncate(time.Second),
		FinishedAt: timePointer(time.Now().UTC().Truncate(time.Second)),
	}

	publisher := tripcompleted.NewPublisher(
		producer,
		topic,
		slog.New(slog.NewTextHandler(io.Discard, nil)),
		noopMetrics{},
		time.Now,
		uuid.New,
	)
	if err := publisher.Publish(context.Background(), completed); err != nil {
		t.Fatalf("publish event: %v", err)
	}

	message := waitForMessage(t, consumer, func(message kafka.Message) bool {
		return strings.Contains(string(message.Value), completed.ID.String())
	})
	if string(message.Key) != completed.ID.String() {
		t.Errorf("key = %q, want trip_id %s", message.Key, completed.ID)
	}

	headers := integrationHeaderMap(message.Headers)
	if headers["event_type"] != "trip.completed" {
		t.Errorf("event_type = %q, want trip.completed", headers["event_type"])
	}
	if headers["event_id"] == "" {
		t.Error("event_id header is empty")
	}
	if headers["content-type"] != "application/json" {
		t.Errorf("content-type = %q, want application/json", headers["content-type"])
	}
	if !strings.Contains(string(message.Value), `"trip_id":"`+completed.ID.String()+`"`) {
		t.Errorf("payload does not contain trip_id: %s", message.Value)
	}
}

func integrationBrokers(t *testing.T) []string {
	t.Helper()

	raw := os.Getenv("BROKER_BROKERS")
	if raw == "" {
		t.Fatal("BROKER_BROKERS is not set: run `tripgoctl environment start` and `tripgoctl connect`")
	}

	parts := strings.Split(raw, ",")
	brokers := make([]string, 0, len(parts))
	for _, part := range parts {
		broker := strings.TrimSpace(part)
		if broker != "" {
			brokers = append(brokers, broker)
		}
	}
	if len(brokers) == 0 {
		t.Fatal("BROKER_BROKERS does not contain a single broker address")
	}
	return brokers
}

func waitForMessage(t *testing.T, consumer *kafka.Consumer, match func(kafka.Message) bool) kafka.Message {
	t.Helper()

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	for {
		messages, err := consumer.Poll(ctx)
		consumer.AllowRebalance()
		if err != nil {
			if ctx.Err() != nil {
				t.Fatal("timed out waiting for a kafka message")
			}
			t.Fatalf("poll kafka: %v", err)
		}
		for _, message := range messages {
			if match(message) {
				return message
			}
		}
	}
}

func integrationHeaderMap(headers []kafka.Header) map[string]string {
	result := make(map[string]string, len(headers))
	for _, header := range headers {
		result[header.Key] = string(header.Value)
	}
	return result
}

func timePointer(value time.Time) *time.Time {
	return &value
}

type noopMetrics struct{}

func (noopMetrics) Publish(context.Context, string, string, string, time.Duration) {}
