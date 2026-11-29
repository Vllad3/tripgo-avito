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

// Worker — сканер устаревших поездок, ограниченная очередь и пул воркеров.
// Сканер — одна горутина, воркеров фиксированное число, горутины на задачи
// не создаются.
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
	pending   map[uuid.UUID]struct{}
	cancelled map[uuid.UUID]struct{}

	wg         sync.WaitGroup
	scanCancel context.CancelFunc
	baseCtx    context.Context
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
		pending:       make(map[uuid.UUID]struct{}, cfg.QueueSize),
		cancelled:     make(map[uuid.UUID]struct{}),
	}, nil
}

// Start запускает сканер и воркеров. Контекст используется только как источник
// значений (в том числе трейса); останавливается компонент через Stop.
func (w *Worker) Start(ctx context.Context) {
	w.startOnce.Do(func() {
		w.baseCtx = context.WithoutCancel(ctx)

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

// Stop останавливает сканер, дожидается опустошения очереди воркерами и
// укладывается в переданный контекст (общий бюджет graceful shutdown).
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
			w.log.Warn("position worker stop timed out; some queued requests were dropped",
				slog.Any("error", err))
		}
	})
	return err
}

// Cancel убирает поездку из набора «сейчас в очереди». Задача, уже лежащая в
// канале, будет отброшена воркером; повторная постановка на этом тике
// подавляется через cancelled.
func (w *Worker) Cancel(tripID uuid.UUID) {
	w.mu.Lock()
	delete(w.pending, tripID)
	w.cancelled[tripID] = struct{}{}
	w.mu.Unlock()
}

// claim проверяет, что поездку не отменили, пока задача ждала в очереди.
// Запись остаётся в pending до окончания обработки: поездка, чей запрос уже
// выполняется, не должна попасть в очередь повторно на следующем тике.
func (w *Worker) claim(tripID uuid.UUID) bool {
	w.mu.Lock()
	defer w.mu.Unlock()

	_, ok := w.pending[tripID]
	return ok
}

// finish убирает поездку из pending после обработки.
func (w *Worker) finish(tripID uuid.UUID) {
	w.mu.Lock()
	delete(w.pending, tripID)
	w.mu.Unlock()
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
