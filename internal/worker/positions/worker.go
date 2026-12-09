package positions

import (
	"context"
	"fmt"
	"log/slog"
	"sync"
	"sync/atomic"
	"time"

	"github.com/google/uuid"
	"go.opentelemetry.io/otel/trace"
	"go.opentelemetry.io/otel/trace/noop"
)

type Worker struct {
	repo    tripRepository
	pusher  pusher
	metrics metrics
	log     *slog.Logger
	tracer  trace.Tracer
	cfg     Config
	now     func() time.Time

	tickerFactory TickerFactory

	queue chan task

	mu        sync.Mutex
	pending   map[uuid.UUID]uint64
	cancelled map[uuid.UUID]struct{}
	lastSent  map[uuid.UUID]time.Time
	nextToken uint64

	wg         sync.WaitGroup
	scanCancel context.CancelFunc
	poolCtx    context.Context
	poolCancel context.CancelFunc
	started    atomic.Bool
	startOnce  sync.Once
	stopOnce   sync.Once
}

func New(repo tripRepository, p pusher, cfg Config, opts Options) (*Worker, error) {
	switch {
	case cfg.CheckInterval <= 0:
		return nil, fmt.Errorf("position check interval must be greater than 0")
	case cfg.StaleAfter <= 0:
		return nil, fmt.Errorf("position stale after must be greater than 0")
	case cfg.Workers <= 0:
		return nil, fmt.Errorf("position workers must be greater than 0")
	case cfg.QueueSize <= 0:
		return nil, fmt.Errorf("position queue size must be greater than 0")
	case cfg.RequestTimeout <= 0:
		return nil, fmt.Errorf("push request timeout must be greater than 0")
	}

	log := opts.Log
	if log == nil {
		log = slog.Default()
	}
	met := opts.Metrics
	if met == nil {
		met = noopMetrics{}
	}
	tp := opts.TracerProvider
	if tp == nil {
		tp = noop.NewTracerProvider()
	}
	factory := opts.Ticker
	if factory == nil {
		factory = realTicker
	}
	now := opts.Now
	if now == nil {
		now = time.Now
	}

	return &Worker{
		repo:          repo,
		pusher:        p,
		metrics:       met,
		log:           log,
		tracer:        tp.Tracer("github.com/Vllad3/tripgo-avito/internal/worker/positions"),
		cfg:           cfg,
		now:           now,
		tickerFactory: factory,
		queue:         make(chan task, cfg.QueueSize),
		pending:       make(map[uuid.UUID]uint64, cfg.QueueSize),
		cancelled:     make(map[uuid.UUID]struct{}),
		lastSent:      make(map[uuid.UUID]time.Time, cfg.QueueSize),
	}, nil
}

func (w *Worker) Start(ctx context.Context) {
	w.startOnce.Do(func() {
		w.poolCtx, w.poolCancel = context.WithCancel(context.WithoutCancel(ctx))

		scanCtx, cancel := context.WithCancel(ctx)
		w.scanCancel = cancel

		w.wg.Add(1)
		go w.scanLoop(scanCtx)

		for i := 0; i < w.cfg.Workers; i++ {
			w.wg.Add(1)
			go w.workerLoop()
		}
		w.started.Store(true)
	})
}

func (w *Worker) Stop(ctx context.Context) error {
	if !w.started.Load() {
		return nil
	}

	var err error
	w.stopOnce.Do(func() {
		w.scanCancel()

		done := make(chan struct{})
		go func() {
			w.wg.Wait()
			close(done)
		}()

		select {
		case <-done:
			w.log.Info("position worker stopped")
		case <-ctx.Done():
			err = ctx.Err()
			w.poolCancel()
			w.log.Warn("position worker stop timed out; in-flight requests cancelled and queued requests dropped",
				slog.Any("error", err))
		}
	})
	return err
}

func (w *Worker) Cancel(tripID uuid.UUID) {
	w.mu.Lock()
	delete(w.pending, tripID)
	w.cancelled[tripID] = struct{}{}
	w.mu.Unlock()
}

func (w *Worker) claim(t task, now time.Time) bool {
	w.mu.Lock()
	defer w.mu.Unlock()

	if t.token == 0 || w.pending[t.trip.ID] != t.token {
		return false
	}
	return !w.inCooldownLocked(t.trip.ID, now)
}

func (w *Worker) finish(t task) {
	w.mu.Lock()
	defer w.mu.Unlock()

	if w.pending[t.trip.ID] == t.token {
		delete(w.pending, t.trip.ID)
	}
}

func (w *Worker) markSent(tripID uuid.UUID, sentAt time.Time) {
	w.mu.Lock()
	w.lastSent[tripID] = sentAt
	w.mu.Unlock()
}

func (w *Worker) inCooldownLocked(tripID uuid.UUID, now time.Time) bool {
	sentAt, ok := w.lastSent[tripID]
	return ok && now.Sub(sentAt) < w.cfg.CheckInterval
}

func (w *Worker) expireLastSent(now time.Time) {
	w.mu.Lock()
	defer w.mu.Unlock()

	for id, sentAt := range w.lastSent {
		if now.Sub(sentAt) >= w.cfg.CheckInterval {
			delete(w.lastSent, id)
		}
	}
}

func (w *Worker) QueueSize() int64 {
	return int64(len(w.queue))
}

type wallTicker struct {
	*time.Ticker
}

func realTicker(period time.Duration) Ticker {
	return wallTicker{Ticker: time.NewTicker(period)}
}

func (t wallTicker) C() <-chan time.Time {
	return t.Ticker.C
}
