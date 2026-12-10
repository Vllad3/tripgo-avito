package push

import (
	"context"
	"fmt"
	"strconv"
	"time"

	"github.com/google/uuid"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/propagation"
	"go.opentelemetry.io/otel/trace"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"

	pushv1 "github.com/Vllad3/tripgo-avito/internal/generated/push/v1"
)

const requestPositionKind = pushv1.PushKind_PUSH_KIND_REQUEST_POSITION

type metrics interface {
	RPC(ctx context.Context, method, code string, duration time.Duration)
}

type Client struct {
	client     pushv1.PushServiceClient
	conn       *grpc.ClientConn
	timeout    time.Duration
	tracer     trace.Tracer
	propagator propagation.TextMapPropagator
	metrics    metrics
}

func New(
	addr string,
	timeout time.Duration,
	tp trace.TracerProvider,
	metrics metrics,
) (*Client, error) {
	conn, err := grpc.NewClient(addr, grpc.WithTransportCredentials(insecure.NewCredentials()))
	if err != nil {
		return nil, fmt.Errorf("create push grpc client: %w", err)
	}

	var tracer trace.Tracer
	if tp != nil {
		tracer = tp.Tracer("github.com/Vllad3/tripgo-avito/internal/gateway/push")
	}

	propagator := otel.GetTextMapPropagator()
	if propagator == nil || len(propagator.Fields()) == 0 {
		propagator = propagation.TraceContext{}
	}

	return &Client{
		client:     pushv1.NewPushServiceClient(conn),
		conn:       conn,
		timeout:    timeout,
		tracer:     tracer,
		propagator: propagator,
		metrics:    metrics,
	}, nil
}

func (c *Client) RequestPosition(ctx context.Context, tripID, driverID uuid.UUID) error {
	ctx, span := c.startSpan(ctx, tripID, driverID)
	defer span.End()

	callCtx, cancel := context.WithTimeout(ctx, c.timeout)
	defer cancel()

	callCtx = c.injectMetadata(callCtx)

	started := time.Now()
	_, err := c.client.SendPush(callCtx, &pushv1.SendPushRequest{
		RequestId:   uuid.NewString(),
		RecipientId: driverID.String(),
		Kind:        requestPositionKind,
		Data:        map[string]string{"trip_id": tripID.String()},
	})
	c.recordMetrics(ctx, err, time.Since(started))
	if err != nil {
		err = fmt.Errorf("send push: %w", err)
		span.RecordError(err)
		span.SetStatus(codes.Error, status.Code(err).String())
		return err
	}

	span.SetStatus(codes.Ok, "")
	return nil
}

func (c *Client) Close() {
	if c.conn != nil {
		_ = c.conn.Close()
	}
}

func (c *Client) startSpan(ctx context.Context, tripID, driverID uuid.UUID) (context.Context, trace.Span) {
	if c.tracer == nil {
		return ctx, trace.SpanFromContext(ctx)
	}
	return c.tracer.Start(ctx, "push.send",
		trace.WithSpanKind(trace.SpanKindClient),
		trace.WithAttributes(
			attribute.String("push.kind", requestPositionKind.String()),
			attribute.String("push.recipient_id", driverID.String()),
			attribute.String("trip.id", tripID.String()),
			attribute.String("rpc.system", "grpc"),
			attribute.String("rpc.method", pushv1.PushService_SendPush_FullMethodName),
		),
	)
}

func (c *Client) injectMetadata(ctx context.Context) context.Context {
	md, ok := metadata.FromOutgoingContext(ctx)
	if !ok {
		md = metadata.MD{}
	}
	c.propagator.Inject(ctx, metadataCarrier(md))
	return metadata.NewOutgoingContext(ctx, md)
}

func (c *Client) recordMetrics(ctx context.Context, err error, duration time.Duration) {
	if c.metrics == nil {
		return
	}
	code := status.Code(err)
	c.metrics.RPC(ctx, pushv1.PushService_SendPush_FullMethodName, strconv.Itoa(int(code)), duration)
}

type metadataCarrier metadata.MD

func (c metadataCarrier) Get(key string) string {
	values := metadata.MD(c).Get(key)
	if len(values) == 0 {
		return ""
	}
	return values[0]
}

func (c metadataCarrier) Set(key, value string) {
	metadata.MD(c).Set(key, value)
}

func (c metadataCarrier) Keys() []string {
	keys := make([]string, 0, len(c))
	for key := range c {
		keys = append(keys, key)
	}
	return keys
}

var _ propagation.TextMapCarrier = metadataCarrier{}
