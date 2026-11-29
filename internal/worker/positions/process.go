package positions

import (
	"context"
	"log/slog"

	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/trace"
)

func (w *Worker) workerLoop() {
	defer w.wg.Done()

	for t := range w.queue {
		w.process(t)
	}
}

func (w *Worker) process(t task) {
	ctx, cancel := context.WithTimeout(w.baseCtx, w.cfg.RequestTimeout)
	defer cancel()

	w.metrics.WorkerActive(ctx, 1)
	defer w.metrics.WorkerActive(ctx, -1)
	w.metrics.QueueSize(ctx, len(w.queue))

	spanOpts := []trace.SpanStartOption{
		trace.WithAttributes(
			attribute.String("trip.id", t.trip.ID.String()),
			attribute.String("driver.id", t.trip.DriverID.String()),
		),
	}
	if t.link.IsValid() {
		spanOpts = append(spanOpts, trace.WithLinks(trace.Link{SpanContext: t.link}))
	}
	ctx, span := w.tracer.Start(ctx, "positions.request", spanOpts...)
	defer span.End()

	// Отмена между постановкой в очередь и обработкой: в Push Service не идём.
	if !w.claim(t.trip.ID) {
		span.SetAttributes(attribute.Bool("position.cancelled", true))
		w.metrics.PositionRequest(ctx, "cancelled", 0)
		return
	}

	start := w.now()
	err := w.pusher.RequestPosition(ctx, t.trip.ID, t.trip.DriverID)
	duration := w.now().Sub(start)
	w.finish(t.trip.ID)

	result := "success"
	if err != nil {
		result = "error"
		span.RecordError(err)
		span.SetStatus(codes.Error, err.Error())
		w.log.WarnContext(ctx, "position request failed",
			slog.String("trip_id", t.trip.ID.String()),
			slog.Any("error", err))
	}
	w.metrics.PositionRequest(ctx, result, duration)
}
