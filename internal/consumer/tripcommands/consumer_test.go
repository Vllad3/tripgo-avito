package tripcommands_test

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/Vllad3/tripgo-avito/internal/consumer/tripcommands"
	tripdomain "github.com/Vllad3/tripgo-avito/internal/domain/trip"
	"github.com/Vllad3/tripgo-avito/internal/infra/kafka"
	createuc "github.com/Vllad3/tripgo-avito/internal/usecase/trip/create"
)

const (
	commandsTopic = "trip.commands.v1"
	dlqTopic      = "trip.commands.v1.dlq"
)

type inbox struct {
	mu       sync.Mutex
	commands map[uuid.UUID]uuid.UUID
}

func newInbox() *inbox {
	return &inbox{commands: make(map[uuid.UUID]uuid.UUID)}
}

func (i *inbox) ClaimCommand(_ context.Context, commandID, tripID uuid.UUID) (bool, error) {
	i.mu.Lock()
	defer i.mu.Unlock()
	if _, ok := i.commands[commandID]; ok {
		return false, nil
	}
	i.commands[commandID] = tripID
	return true, nil
}

type tx struct{}

func (tx) Do(ctx context.Context, fn func(context.Context) error) error {
	return fn(ctx)
}

type createFake struct {
	mu     sync.Mutex
	calls  int
	err    error
	called chan struct{}
}

func (f *createFake) ExecuteWithID(_ context.Context, id uuid.UUID, _ createuc.Input) (*tripdomain.Trip, error) {
	f.mu.Lock()
	f.calls++
	f.mu.Unlock()
	select {
	case f.called <- struct{}{}:
	default:
	}
	if f.err != nil {
		return nil, f.err
	}
	return &tripdomain.Trip{ID: id, Status: tripdomain.StatusActive}, nil
}

type fakeConsumer struct {
	mu       sync.Mutex
	messages []kafka.Message
	commit   chan []kafka.Message
	allowed  chan struct{}
}

func newFakeConsumer(messages ...kafka.Message) *fakeConsumer {
	return &fakeConsumer{
		messages: messages,
		commit:   make(chan []kafka.Message, 8),
		allowed:  make(chan struct{}, 8),
	}
}

func (c *fakeConsumer) Poll(ctx context.Context) ([]kafka.Message, error) {
	c.mu.Lock()
	if len(c.messages) > 0 {
		messages := c.messages
		c.messages = nil
		c.mu.Unlock()
		return messages, nil
	}
	c.mu.Unlock()

	<-ctx.Done()
	return nil, ctx.Err()
}

func (c *fakeConsumer) Commit(_ context.Context, messages []kafka.Message) error {
	c.commit <- messages
	return nil
}

func (c *fakeConsumer) AllowRebalance() {
	c.allowed <- struct{}{}
}

func (c *fakeConsumer) Lag(context.Context) (int64, error) {
	return 0, nil
}

func (c *fakeConsumer) Close() {}

type dlqFake struct {
	messages chan kafka.Message
	err      error
}

func (d *dlqFake) Publish(_ context.Context, msg kafka.Message) error {
	if d.err != nil {
		return d.err
	}
	d.messages <- msg
	return nil
}

type metricsFake struct {
	results chan string
}

func (m *metricsFake) CommandConsumed(_ context.Context, result string) {
	m.results <- result
}

func (m *metricsFake) ConsumerLag(context.Context, int64) {}

func validCommand(commandID, driverID uuid.UUID) []byte {
	return []byte(fmt.Sprintf(`{
		"command_id": %q,
		"user_id": %q,
		"driver_id": %q,
		"start_point": {"latitude": 59.9398, "longitude": 30.3146},
		"end_point": {"latitude": 59.9290, "longitude": 30.3626},
		"price": 1450,
		"issued_at": "2026-08-24T12:00:00Z",
		"unknown_field": "ignored"
	}`, commandID, uuid.New(), driverID))
}

func newConsumer(
	t *testing.T,
	client *fakeConsumer,
	handler *tripcommands.Handler,
	dlq *dlqFake,
	metrics *metricsFake,
) *tripcommands.Consumer {
	t.Helper()

	consumer, err := tripcommands.NewConsumer(
		client,
		handler,
		dlq,
		tripcommands.Config{
			Topic:           commandsTopic,
			DeadLetterTopic: dlqTopic,
			Workers:         2,
			ProcessTimeout:  time.Second,
		},
		tripcommands.Options{
			Log:     slog.New(slog.NewTextHandler(io.Discard, nil)),
			Metrics: metrics,
			Now:     func() time.Time { return time.Date(2026, 8, 24, 12, 0, 0, 0, time.UTC) },
		},
	)
	if err != nil {
		t.Fatalf("new consumer: %v", err)
	}
	return consumer
}

func waitValue[T any](t *testing.T, ch <-chan T) T {
	t.Helper()
	select {
	case value := <-ch:
		return value
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for a value")
		var zero T
		return zero
	}
}

func TestConsumer_ValidCommandCreatesTripAndCommits(t *testing.T) {
	driverID := uuid.New()
	commandID := uuid.New()
	client := newFakeConsumer(kafka.Message{
		Topic:     commandsTopic,
		Partition: 0,
		Offset:    10,
		Key:       []byte(driverID.String()),
		Value:     validCommand(commandID, driverID),
	})
	dlq := &dlqFake{messages: make(chan kafka.Message, 4)}
	metrics := &metricsFake{results: make(chan string, 8)}
	creator := &createFake{called: make(chan struct{}, 4)}
	handler := tripcommands.NewHandler(newInbox(), tx{}, creator, uuid.New)
	consumer := newConsumer(t, client, handler, dlq, metrics)

	consumer.Start(context.Background())
	waitValue(t, creator.called)
	committed := waitValue(t, client.commit)
	waitValue(t, metrics.results)

	if len(committed) != 1 || committed[0].Offset != 10 {
		t.Errorf("committed = %+v", committed)
	}
	if creator.calls != 1 {
		t.Errorf("create calls = %d, want 1", creator.calls)
	}
	if len(dlq.messages) != 0 {
		t.Errorf("dlq messages = %d, want 0", len(dlq.messages))
	}
	stopConsumer(t, consumer)
}

func TestHandler_DuplicateCommandDoesNotCreateSecondTrip(t *testing.T) {
	commandID := uuid.New()
	driverID := uuid.New()
	command, err := tripcommands.ParseCommand(validCommand(commandID, driverID))
	if err != nil {
		t.Fatalf("parse command: %v", err)
	}

	creator := &createFake{called: make(chan struct{}, 4)}
	handler := tripcommands.NewHandler(newInbox(), tx{}, creator, uuid.New)

	first, err := handler.Handle(context.Background(), command)
	if err != nil {
		t.Fatalf("first handle: %v", err)
	}
	second, err := handler.Handle(context.Background(), command)
	if err != nil {
		t.Fatalf("second handle: %v", err)
	}

	if first != "ok" || second != "duplicate" {
		t.Errorf("results = %q/%q, want ok/duplicate", first, second)
	}
	if creator.calls != 1 {
		t.Errorf("create calls = %d, want 1", creator.calls)
	}
}

func TestHandler_ProcessingError(t *testing.T) {
	command, err := tripcommands.ParseCommand(validCommand(uuid.New(), uuid.New()))
	if err != nil {
		t.Fatalf("parse command: %v", err)
	}

	creator := &createFake{called: make(chan struct{}, 1), err: errors.New("db is down")}
	handler := tripcommands.NewHandler(newInbox(), tx{}, creator, uuid.New)

	if _, err := handler.Handle(context.Background(), command); err == nil {
		t.Fatal("expected processing error")
	}
}

func TestConsumer_BrokenMessageGoesToDLQAndDoesNotBlockPartition(t *testing.T) {
	driverID := uuid.New()
	client := newFakeConsumer(
		kafka.Message{
			Topic:     commandsTopic,
			Partition: 3,
			Offset:    20,
			Key:       []byte(driverID.String()),
			Value:     []byte("{not json"),
			Headers:   []kafka.Header{{Key: "content-type", Value: []byte("application/json")}},
		},
		kafka.Message{
			Topic:     commandsTopic,
			Partition: 3,
			Offset:    21,
			Key:       []byte(driverID.String()),
			Value:     validCommand(uuid.New(), driverID),
		},
	)
	dlq := &dlqFake{messages: make(chan kafka.Message, 4)}
	metrics := &metricsFake{results: make(chan string, 8)}
	creator := &createFake{called: make(chan struct{}, 4)}
	handler := tripcommands.NewHandler(newInbox(), tx{}, creator, uuid.New)
	consumer := newConsumer(t, client, handler, dlq, metrics)

	consumer.Start(context.Background())
	dead := waitValue(t, dlq.messages)
	committed := waitValue(t, client.commit)
	firstResult := waitValue(t, metrics.results)
	secondResult := waitValue(t, metrics.results)

	if firstResult != "dlq" || secondResult != "ok" {
		t.Errorf("results = %q/%q, want dlq/ok", firstResult, secondResult)
	}
	if len(committed) != 2 || committed[0].Offset != 20 || committed[1].Offset != 21 {
		t.Errorf("committed = %+v, want offsets 20 and 21", committed)
	}
	if dead.Topic != dlqTopic || string(dead.Key) != driverID.String() || string(dead.Value) != "{not json" {
		t.Errorf("dlq message = %+v", dead)
	}
	headers := headerMap(dead.Headers)
	for _, key := range []string{
		"dlq.reason", "dlq.error", "dlq.original_topic", "dlq.original_partition",
		"dlq.original_offset", "dlq.occurred_at",
	} {
		if headers[key] == "" {
			t.Errorf("header %s is empty; headers = %v", key, headers)
		}
	}
	if headers["dlq.reason"] != "invalid_message" {
		t.Errorf("dlq.reason = %q", headers["dlq.reason"])
	}
	if headers["dlq.original_topic"] != commandsTopic ||
		headers["dlq.original_partition"] != "3" ||
		headers["dlq.original_offset"] != "20" {
		t.Errorf("original headers = %v", headers)
	}
	if headers["content-type"] != "application/json" {
		t.Errorf("original content-type header was lost")
	}

	stopConsumer(t, consumer)
}

func stopConsumer(t *testing.T, consumer *tripcommands.Consumer) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	if err := consumer.Stop(ctx); err != nil {
		t.Fatalf("stop consumer: %v", err)
	}
}

func headerMap(headers []kafka.Header) map[string]string {
	result := make(map[string]string, len(headers))
	for _, header := range headers {
		result[header.Key] = string(header.Value)
	}
	return result
}
