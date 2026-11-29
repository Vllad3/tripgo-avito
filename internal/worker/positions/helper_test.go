package positions_test

import (
	"context"
	"io"
	"log/slog"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"go.uber.org/mock/gomock"

	"github.com/Vllad3/tripgo-avito/internal/domain/trip"
	"github.com/Vllad3/tripgo-avito/internal/worker/positions"
)

type manualTicker struct {
	ch   chan time.Time
	once sync.Once
}

func newManualTicker() *manualTicker {
	return &manualTicker{ch: make(chan time.Time, 1)}
}

func (t *manualTicker) C() <-chan time.Time { return t.ch }

func (t *manualTicker) Stop() {
	t.once.Do(func() { close(t.ch) })
}

func (t *manualTicker) Tick() {
	select {
	case t.ch <- time.Now():
	default:
	}
}

func stale(id uuid.UUID) trip.StaleTrip {
	return trip.StaleTrip{
		ID:         id,
		DriverID:   uuid.New(),
		LastSeenAt: time.Now().UTC().Add(-time.Hour),
	}
}

type deps struct {
	repo     *MocktripRepository
	pusher   *Mockpusher
	met      *Mockmetrics
	results  chan string
	requests chan string
	tick     *manualTicker
}

func newDeps(t *testing.T) *deps {
	t.Helper()

	ctrl := gomock.NewController(t)
	d := &deps{
		repo:     NewMocktripRepository(ctrl),
		pusher:   NewMockpusher(ctrl),
		met:      NewMockmetrics(ctrl),
		results:  make(chan string, 64),
		requests: make(chan string, 64),
		tick:     newManualTicker(),
	}

	d.met.EXPECT().StaleCheck(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, result string) { d.results <- result },
	).AnyTimes()
	d.met.EXPECT().QueueSize(gomock.Any(), gomock.Any()).AnyTimes()
	d.met.EXPECT().WorkerActive(gomock.Any(), gomock.Any()).AnyTimes()
	d.met.EXPECT().PositionRequest(gomock.Any(), gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, result string, _ time.Duration) { d.requests <- result },
	).AnyTimes()

	return d
}

func newWorker(t *testing.T, d *deps, workers, queueSize int) *positions.Worker {
	t.Helper()

	w, err := positions.New(
		d.repo,
		d.pusher,
		positions.Config{
			CheckInterval:  time.Hour,
			StaleAfter:     time.Minute,
			Workers:        workers,
			QueueSize:      queueSize,
			RequestTimeout: time.Second,
		},
		positions.Options{
			Log:     slog.New(slog.NewTextHandler(io.Discard, nil)),
			Metrics: d.met,
			Ticker:  func(time.Duration) positions.Ticker { return d.tick },
			Now:     time.Now,
		},
	)
	if err != nil {
		t.Fatalf("new worker: %v", err)
	}
	return w
}

func waitResult(t *testing.T, results <-chan string, want string) {
	t.Helper()

	select {
	case got := <-results:
		if got != want {
			t.Fatalf("stale check result = %q, want %q", got, want)
		}
	case <-time.After(2 * time.Second):
		t.Fatalf("timed out waiting for stale check result %q", want)
	}
}

func waitRequest(t *testing.T, requests <-chan string, want string) {
	t.Helper()

	select {
	case got := <-requests:
		if got != want {
			t.Fatalf("position request result = %q, want %q", got, want)
		}
	case <-time.After(2 * time.Second):
		t.Fatalf("timed out waiting for position request result %q", want)
	}
}

func waitAnyRequest(t *testing.T, requests <-chan string) string {
	t.Helper()

	select {
	case got := <-requests:
		return got
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for a position request result")
		return ""
	}
}

func waitSignal(t *testing.T, ch <-chan struct{}, what string) {
	t.Helper()

	select {
	case <-ch:
	case <-time.After(2 * time.Second):
		t.Fatalf("timed out waiting for %s", what)
	}
}
