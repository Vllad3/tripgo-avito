package push_test

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/google/uuid"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/propagation"
	"go.opentelemetry.io/otel/trace"

	"github.com/Vllad3/tripgo-avito/internal/gateway/push"
)

func TestClient_RequestPosition(t *testing.T) {
	tripID := uuid.New()
	driverID := uuid.New()
	var got push.Request

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			t.Errorf("method = %s, want POST", r.Method)
		}
		if r.URL.Path != "/api/v1/push" {
			t.Errorf("path = %s, want /api/v1/push", r.URL.Path)
		}
		if ct := r.Header.Get("Content-Type"); ct != "application/json" {
			t.Errorf("content-type = %q", ct)
		}
		if err := json.NewDecoder(r.Body).Decode(&got); err != nil {
			t.Errorf("decode body: %v", err)
		}
		w.WriteHeader(http.StatusAccepted)
	}))
	defer srv.Close()

	c, err := push.New(srv.URL, time.Second, nil)
	if err != nil {
		t.Fatalf("new client: %v", err)
	}
	defer c.Close()

	if err := c.RequestPosition(context.Background(), tripID, driverID); err != nil {
		t.Fatalf("request position: %v", err)
	}
	if got.Kind != "REQUEST_POSITION" || got.RecipientID != driverID {
		t.Errorf("request = %+v", got)
	}
	if got.RequestID == "" {
		t.Error("request_id is empty")
	}
	if got.Data["trip_id"] != tripID.String() {
		t.Errorf("data = %v, want trip_id %s", got.Data, tripID)
	}
}

func TestClient_InjectsTraceparent(t *testing.T) {
	old := otel.GetTextMapPropagator()
	otel.SetTextMapPropagator(propagation.TraceContext{})
	t.Cleanup(func() { otel.SetTextMapPropagator(old) })

	var got string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got = r.Header.Get("traceparent")
		w.WriteHeader(http.StatusAccepted)
	}))
	defer srv.Close()

	c, err := push.New(srv.URL, time.Second, nil)
	if err != nil {
		t.Fatalf("new client: %v", err)
	}
	defer c.Close()

	traceID := trace.TraceID{1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14, 15, 16}
	spanID := trace.SpanID{1, 2, 3, 4, 5, 6, 7, 8}
	sc := trace.NewSpanContext(trace.SpanContextConfig{
		TraceID:    traceID,
		SpanID:     spanID,
		TraceFlags: trace.FlagsSampled,
	})
	ctx := trace.ContextWithSpanContext(context.Background(), sc)

	if err := c.RequestPosition(ctx, uuid.New(), uuid.New()); err != nil {
		t.Fatalf("request position: %v", err)
	}
	want := "00-" + traceID.String() + "-" + spanID.String() + "-01"
	if got != want {
		t.Fatalf("traceparent = %q, want %q", got, want)
	}
}

func TestClient_HTTPError(t *testing.T) {
	for _, status := range []int{http.StatusBadRequest, http.StatusTooManyRequests, http.StatusServiceUnavailable} {
		t.Run(http.StatusText(status), func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.WriteHeader(status)
			}))
			defer srv.Close()

			c, err := push.New(srv.URL, time.Second, nil)
			if err != nil {
				t.Fatalf("new client: %v", err)
			}
			defer c.Close()

			err = c.RequestPosition(context.Background(), uuid.New(), uuid.New())
			var httpErr *push.HTTPError
			if !errors.As(err, &httpErr) {
				t.Fatalf("error = %v, want *push.HTTPError", err)
			}
			if httpErr.StatusCode != status {
				t.Errorf("status = %d, want %d", httpErr.StatusCode, status)
			}
		})
	}
}

func TestClient_TransportError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {}))
	url := srv.URL
	srv.Close()

	c, err := push.New(url, time.Second, nil)
	if err != nil {
		t.Fatalf("new client: %v", err)
	}
	defer c.Close()

	err = c.RequestPosition(context.Background(), uuid.New(), uuid.New())
	if err == nil {
		t.Fatal("expected transport error")
	}
	var httpErr *push.HTTPError
	if errors.As(err, &httpErr) {
		t.Fatalf("error = %v, want transport error, not HTTPError", err)
	}
}
