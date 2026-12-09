package positions

import (
	"context"
	"fmt"
	"log/slog"
	"runtime/debug"

	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/trace"
)

func (w *Worker) workerLoop() {
	defer w.wg.Done()

	for {
		select {
		case <-w.poolCtx.Done():
			return
		case t, ok := <-w.queue:
			if !ok {
				return
			}
			w.process(t)
		}
	}
}

func (w *Worker) process(t task) {
	if w.poolCtx.Err() != nil {
		return
	}

	ctx, cancel := context.WithTimeout(w.poolCtx, w.cfg.RequestTimeout)
	defer cancel()

	started := w.now()
	w.metrics.WorkerActive(ctx, 1)
	defer w.metrics.WorkerActive(ctx, -1)

	var span trace.Span
	defer func() {
		if r := recover(); r != nil {
			err := fmt.Errorf("panic while requesting position: %v", r)
			if span != nil {
				span.RecordError(err)
				span.SetStatus(codes.Error, err.Error())
				span.End()
			}
			w.log.ErrorContext(ctx, "position request panicked",
				slog.String("trip_id", t.trip.ID.String()),
				slog.Any("panic", r),
				slog.String("stack", string(debug.Stack())))
			w.finish(t)
			w.metrics.PositionRequest(ctx, "error", w.now().Sub(started))
			return
		}
		if span != nil {
			span.End()
		}
	}()

	spanOpts := []trace.SpanStartOption{
		trace.WithAttributes(
			attribute.String("trip.id", t.trip.ID.String()),
			attribute.String("driver.id", t.trip.DriverID.String()),
		),
	}
	if t.link.IsValid() {
		spanOpts = append(spanOpts, trace.WithLinks(trace.Link{SpanContext: t.link}))
	}
	ctx, span = w.tracer.Start(ctx, "positions.request", spanOpts...)

	if !w.claim(t, w.now()) {
		span.SetAttributes(attribute.Bool("position.cancelled", true))
		w.metrics.PositionRequest(ctx, "cancelled", 0)
		return
	}

	if w.poolCtx.Err() != nil {
		w.finish(t)
		return
	}

	sentAt := w.now()
	w.markSent(t.trip.ID, sentAt)
	err := w.pusher.RequestPosition(ctx, t.trip.ID, t.trip.DriverID)
	duration := w.now().Sub(sentAt)
	w.finish(t)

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
