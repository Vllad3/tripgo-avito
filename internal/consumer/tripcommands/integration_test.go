//go:build integration

package tripcommands_test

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
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Vllad3/tripgo-avito/internal/consumer/tripcommands"
	"github.com/Vllad3/tripgo-avito/internal/infra/kafka"
	"github.com/Vllad3/tripgo-avito/internal/infra/postgres"
	"github.com/Vllad3/tripgo-avito/internal/infra/postgres/transaction"
	triprepo "github.com/Vllad3/tripgo-avito/internal/repository/trip"
	createuc "github.com/Vllad3/tripgo-avito/internal/usecase/trip/create"
)

func TestIntegration_ConsumerProcessesCommandsWithRealBroker(t *testing.T) {
	brokers := integrationBrokers(t)
	commandsTopic := requireEnv(t, "TRIP_COMMANDS_TOPIC")
	dlqTopic := requireEnv(t, "TRIP_COMMANDS_DLQ_TOPIC")
	databaseURL := requireEnv(t, "DATABASE_URL")

	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()

	pool, err := postgres.NewPool(ctx, postgres.Config{
		URL:             databaseURL,
		MaxConns:        5,
		MinConns:        1,
		MaxConnLifetime: 30 * time.Minute,
		ConnectTimeout:  5 * time.Second,
	}, nil, nil)
	if err != nil {
		t.Fatalf("connect to database: %v", err)
	}
	t.Cleanup(pool.Close)

	driverID := uuid.New()
	commandID := uuid.New()
	t.Cleanup(func() {
		_, _ = pool.Exec(context.Background(), "DELETE FROM trips WHERE driver_id = $1", driverID)
	})

	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	tx := transaction.New(pool, 5*time.Second)
	repo := triprepo.New(pool, 5*time.Second)
	createUC := createuc.New(repo, repo, tx, log, noopCreateMetrics{}, time.Now, uuid.New)

	producer, err := kafka.NewProducer(brokers, 10*time.Second)
	if err != nil {
		t.Fatalf("create producer: %v", err)
	}
	t.Cleanup(producer.Close)

	client, err := kafka.NewConsumer(
		brokers,
		fmt.Sprintf("trip-service-it-commands-%d", time.Now().UnixNano()),
		commandsTopic,
		10*time.Second,
	)
	if err != nil {
		t.Fatalf("create commands consumer: %v", err)
	}
	metrics := newIntegrationMetrics()
	consumer, err := tripcommands.NewConsumer(
		client,
		tripcommands.NewHandler(repo, tx, createUC, uuid.New),
		producer,
		tripcommands.Config{
			Topic:           commandsTopic,
			DeadLetterTopic: dlqTopic,
			Workers:         2,
			ProcessTimeout:  10 * time.Second,
		},
		tripcommands.Options{
			Log:     log,
			Metrics: metrics,
			Now:     time.Now,
		},
	)
	if err != nil {
		client.Close()
		t.Fatalf("create commands consumer: %v", err)
	}
	t.Cleanup(func() {
		stopCtx, stopCancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer stopCancel()
		if err := consumer.Stop(stopCtx); err != nil {
			t.Errorf("stop consumer: %v", err)
		}
		consumer.Close()
	})

	dlqConsumer, err := kafka.NewConsumer(
		brokers,
		fmt.Sprintf("trip-service-it-dlq-%d", time.Now().UnixNano()),
		dlqTopic,
		10*time.Second,
	)
	if err != nil {
		t.Fatalf("create dlq consumer: %v", err)
	}
	t.Cleanup(dlqConsumer.Close)

	consumer.Start(context.Background())

	malformed := []byte(fmt.Sprintf(`{"broken":"%s"}`, uuid.NewString()))
	publishCommand(t, producer, commandsTopic, driverID, malformed)

	valid := validCommand(commandID, driverID)
	publishCommand(t, producer, commandsTopic, driverID, valid)

	// Обе команды пришли в одну партицию: битая уходит в DLQ, валидная
	// создаёт поездку, то есть партиция не блокируется.
	waitForResult(t, metrics, "dlq")
	waitForResult(t, metrics, "ok")

	var tripID uuid.UUID
	waitForQuery(t, pool, "SELECT id FROM trips WHERE driver_id = $1", []any{driverID}, &tripID)

	deadLetter := waitForMessage(t, dlqConsumer, func(message kafka.Message) bool {
		return string(message.Value) == string(malformed)
	})
	headers := headerMap(deadLetter.Headers)
	if headers["dlq.reason"] != "invalid_message" {
		t.Errorf("dlq.reason = %q, want invalid_message", headers["dlq.reason"])
	}
	for _, key := range []string{
		"dlq.error", "dlq.original_topic", "dlq.original_partition",
		"dlq.original_offset", "dlq.occurred_at",
	} {
		if headers[key] == "" {
			t.Errorf("header %s is empty; headers = %v", key, headers)
		}
	}
	if headers["dlq.original_topic"] != commandsTopic {
		t.Errorf("dlq.original_topic = %q, want %q", headers["dlq.original_topic"], commandsTopic)
	}

	// Повторная доставка той же команды не создаёт вторую поездку.
	publishCommand(t, producer, commandsTopic, driverID, valid)
	waitForResult(t, metrics, "duplicate")

	var trips int
	if err := pool.QueryRow(ctx, "SELECT count(*) FROM trips WHERE driver_id = $1", driverID).Scan(&trips); err != nil {
		t.Fatalf("count trips: %v", err)
	}
	if trips != 1 {
		t.Errorf("trips for driver = %d, want 1", trips)
	}

	var processed int
	if err := pool.QueryRow(ctx,
		"SELECT count(*) FROM processed_commands WHERE command_id = $1", commandID,
	).Scan(&processed); err != nil {
		t.Fatalf("count processed commands: %v", err)
	}
	if processed != 1 {
		t.Errorf("processed_commands rows = %d, want 1", processed)
	}
}

func publishCommand(t *testing.T, producer *kafka.Producer, topic string, driverID uuid.UUID, payload []byte) {
	t.Helper()

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	if err := producer.Publish(ctx, kafka.Message{
		Topic:   topic,
		Key:     []byte(driverID.String()),
		Value:   payload,
		Headers: []kafka.Header{{Key: "content-type", Value: []byte("application/json")}},
	}); err != nil {
		t.Fatalf("publish command: %v", err)
	}
}

func integrationBrokers(t *testing.T) []string {
	t.Helper()

	raw := requireEnv(t, "BROKER_BROKERS")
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

func requireEnv(t *testing.T, key string) string {
	t.Helper()

	value := os.Getenv(key)
	if value == "" {
		t.Fatalf("%s is not set: run `tripgoctl environment start` and `tripgoctl connect`", key)
	}
	return value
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

func waitForQuery(t *testing.T, pool *pgxpool.Pool, query string, args []any, dest *uuid.UUID) {
	t.Helper()

	deadline := time.Now().Add(30 * time.Second)
	for {
		err := pool.QueryRow(context.Background(), query, args...).Scan(dest)
		if err == nil {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for query %q: %v", query, err)
		}
		time.Sleep(100 * time.Millisecond)
	}
}

type integrationMetrics struct {
	results chan string
}

func newIntegrationMetrics() *integrationMetrics {
	return &integrationMetrics{results: make(chan string, 64)}
}

func (m *integrationMetrics) CommandConsumed(_ context.Context, result string) {
	select {
	case m.results <- result:
	default:
	}
}

func (m *integrationMetrics) ConsumerLag(context.Context, int64) {}

func waitForResult(t *testing.T, metrics *integrationMetrics, want string) {
	t.Helper()

	deadline := time.After(30 * time.Second)
	for {
		select {
		case got := <-metrics.results:
			if got == want {
				return
			}
		case <-deadline:
			t.Fatalf("timed out waiting for result %q", want)
		}
	}
}

type noopCreateMetrics struct{}

func (noopCreateMetrics) TripCreated(context.Context) {}
