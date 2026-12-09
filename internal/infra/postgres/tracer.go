package postgres

import (
	"context"
	"regexp"
	"strings"

	"github.com/jackc/pgx/v5"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/trace"
)

var tableNameRegex = regexp.MustCompile(`(?i)(?:insert\s+into|update|delete\s+from|from)\s+([a-z0-9_"]+)`)

type sqlKey struct{}

type tracingWrapper struct {
	next pgx.QueryTracer
}

func NewTracingWrapper(next pgx.QueryTracer) pgx.QueryTracer {
	return &tracingWrapper{next: next}
}

func (t *tracingWrapper) TraceQueryStart(ctx context.Context, conn *pgx.Conn, data pgx.TraceQueryStartData) context.Context {
	ctx = context.WithValue(ctx, sqlKey{}, data.SQL)
	return t.next.TraceQueryStart(ctx, conn, data)
}

func (t *tracingWrapper) TraceQueryEnd(ctx context.Context, conn *pgx.Conn, data pgx.TraceQueryEndData) {
	span := trace.SpanFromContext(ctx)

	if sql, ok := ctx.Value(sqlKey{}).(string); ok {
		if match := tableNameRegex.FindStringSubmatch(sql); len(match) > 1 {
			table := strings.Trim(match[1], `"`)
			span.SetAttributes(attribute.String("db.collection.name", table))
		}
	}

	if data.Err != nil {
		span.SetAttributes(attribute.String("error.type", "database_error"))
		span.SetStatus(codes.Error, data.Err.Error())
	}

	t.next.TraceQueryEnd(ctx, conn, data)
}
