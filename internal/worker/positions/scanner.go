package positions

import (
	"context"
	"log/slog"

	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/trace"

	"github.com/Vllad3/tripgo-avito/internal/domain/trip"
)

func (w *Worker) scanLoop(ctx context.Context) {
	defer w.wg.Done()

	tick := w.tickerFactory(w.cfg.CheckInterval)
	defer tick.Stop()
	defer close(w.queue)

	for {
		select {
		case <-ctx.Done():
			return
		default:
		}

		select {
		case <-ctx.Done():
			return
		case <-tick.C():
			w.scan(ctx)
		}
	}
}

func (w *Worker) scan(ctx context.Context) {
	ctx, span := w.tracer.Start(ctx, "positions.stale_scan",
		trace.WithAttributes(
			attribute.Int64("position.stale_after_seconds", int64(w.cfg.StaleAfter.Seconds())),
		),
	)
	defer span.End()
	defer w.clearCancelled()

	w.expireLastSent(w.now())

	trips, err := w.repo.StaleTrips(ctx, w.cfg.StaleAfter)
	if err != nil {
		span.RecordError(err)
		span.SetStatus(codes.Error, err.Error())
		w.log.WarnContext(ctx, "stale trip scan failed", slog.Any("error", err))
		return
	}

	span.SetAttributes(attribute.Int("position.stale_trips", len(trips)))
	link := trace.SpanContextFromContext(ctx)

	for _, t := range trips {
		if ctx.Err() != nil {
			return
		}
		w.enqueue(ctx, t, link)
	}
}

func (w *Worker) clearCancelled() {
	w.mu.Lock()
	clear(w.cancelled)
	w.mu.Unlock()
}

func (w *Worker) enqueue(ctx context.Context, t trip.StaleTrip, link trace.SpanContext) {
	now := w.now()
	w.mu.Lock()

	if _, ok := w.cancelled[t.ID]; ok {
		w.mu.Unlock()
		return
	}
	if _, ok := w.pending[t.ID]; ok {
		w.mu.Unlock()
		w.metrics.StaleCheck(ctx, "duplicate")
		return
	}
	if w.inCooldownLocked(t.ID, now) {
		w.mu.Unlock()
		w.metrics.StaleCheck(ctx, "throttled")
		return
	}

	w.nextToken++
	token := w.nextToken

	select {
	case w.queue <- task{trip: t, link: link, token: token}:
		w.pending[t.ID] = token
		w.mu.Unlock()
		w.metrics.StaleCheck(ctx, "queued")
	default:
		w.mu.Unlock()
		w.metrics.StaleCheck(ctx, "dropped")
		w.log.WarnContext(ctx, "position request queue is full; stale trip dropped",
			slog.String("trip_id", t.ID.String()))
	}
}
