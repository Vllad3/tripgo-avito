package push

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/google/uuid"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/propagation"
	"go.opentelemetry.io/otel/trace"
)

const (
	requestPositionKind = "REQUEST_POSITION"
	pushPath            = "/api/v1/push"
)

type HTTPError struct {
	StatusCode int
}

func (e *HTTPError) Error() string {
	return fmt.Sprintf("push service returned status %d", e.StatusCode)
}

type Request struct {
	RequestID   string            `json:"request_id"`
	RecipientID uuid.UUID         `json:"recipient_id"`
	Kind        string            `json:"kind"`
	Data        map[string]string `json:"data"`
}

type Client struct {
	url        string
	client     *http.Client
	tracer     trace.Tracer
	propagator propagation.TextMapPropagator
}

func New(baseURL string, timeout time.Duration, tp trace.TracerProvider) (*Client, error) {
	parsed, err := url.Parse(baseURL)
	if err != nil || parsed.Host == "" || (parsed.Scheme != "http" && parsed.Scheme != "https") {
		return nil, fmt.Errorf("invalid push service URL %q", baseURL)
	}

	transport := &http.Transport{
		Proxy: http.ProxyFromEnvironment,
		DialContext: (&net.Dialer{
			Timeout:   timeout,
			KeepAlive: 30 * time.Second,
		}).DialContext,
		TLSHandshakeTimeout:   timeout,
		ResponseHeaderTimeout: timeout,
		ExpectContinueTimeout: timeout,
		MaxIdleConns:          100,
		MaxIdleConnsPerHost:   10,
		IdleConnTimeout:       30 * time.Second,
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
		url:        strings.TrimRight(baseURL, "/") + pushPath,
		client:     &http.Client{Transport: transport, Timeout: timeout},
		tracer:     tracer,
		propagator: propagator,
	}, nil
}

func (c *Client) RequestPosition(ctx context.Context, tripID, driverID uuid.UUID) error {
	ctx, span := c.startSpan(ctx, tripID, driverID)
	defer span.End()

	body, err := json.Marshal(Request{
		RequestID:   uuid.NewString(),
		RecipientID: driverID,
		Kind:        requestPositionKind,
		Data:        map[string]string{"trip_id": tripID.String()},
	})
	if err != nil {
		err = fmt.Errorf("encode push request: %w", err)
		span.RecordError(err)
		span.SetStatus(codes.Error, err.Error())
		return err
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.url, bytes.NewReader(body))
	if err != nil {
		err = fmt.Errorf("build push request: %w", err)
		span.RecordError(err)
		span.SetStatus(codes.Error, err.Error())
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	c.propagator.Inject(ctx, propagation.HeaderCarrier(req.Header))

	resp, err := c.client.Do(req)
	if err != nil {
		err = fmt.Errorf("send push request: %w", err)
		span.RecordError(err)
		span.SetStatus(codes.Error, err.Error())
		return err
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, resp.Body)

	if resp.StatusCode != http.StatusAccepted {
		err = &HTTPError{StatusCode: resp.StatusCode}
		span.RecordError(err)
		span.SetStatus(codes.Error, err.Error())
		return err
	}

	span.SetStatus(codes.Ok, "")
	return nil
}

func (c *Client) Close() {
	c.client.CloseIdleConnections()
}

func (c *Client) startSpan(ctx context.Context, tripID, driverID uuid.UUID) (context.Context, trace.Span) {
	if c.tracer == nil {
		return ctx, trace.SpanFromContext(ctx)
	}
	return c.tracer.Start(ctx, "push.send",
		trace.WithSpanKind(trace.SpanKindClient),
		trace.WithAttributes(
			attribute.String("push.kind", requestPositionKind),
			attribute.String("push.recipient_id", driverID.String()),
			attribute.String("trip.id", tripID.String()),
			attribute.String("http.request.method", http.MethodPost),
			attribute.String("url.full", c.url),
		),
	)
}
