package push_test

import (
	"context"
	"net"
	"strconv"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"go.opentelemetry.io/otel/trace"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"

	"github.com/Vllad3/tripgo-avito/internal/gateway/push"
	pushv1 "github.com/Vllad3/tripgo-avito/internal/generated/push/v1"
)

type testServer struct {
	pushv1.UnimplementedPushServiceServer

	mu      sync.Mutex
	request *pushv1.SendPushRequest
	handler func(context.Context, *pushv1.SendPushRequest) (*pushv1.SendPushResponse, error)
}

func (s *testServer) SendPush(ctx context.Context, req *pushv1.SendPushRequest) (*pushv1.SendPushResponse, error) {
	s.mu.Lock()
	s.request = req
	s.mu.Unlock()
	if s.handler != nil {
		return s.handler(ctx, req)
	}
	return &pushv1.SendPushResponse{}, nil
}

func startServer(t *testing.T, srv *testServer) string {
	t.Helper()

	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}

	grpcServer := grpc.NewServer()
	pushv1.RegisterPushServiceServer(grpcServer, srv)
	done := make(chan struct{})
	go func() {
		defer close(done)
		_ = grpcServer.Serve(listener)
	}()

	t.Cleanup(func() {
		grpcServer.GracefulStop()
		<-done
	})
	return listener.Addr().String()
}

func TestClient_RequestPosition(t *testing.T) {
	srv := &testServer{}
	addr := startServer(t, srv)

	client, err := push.New(addr, time.Second, nil, nil)
	if err != nil {
		t.Fatalf("new client: %v", err)
	}
	defer client.Close()

	tripID := uuid.New()
	driverID := uuid.New()
	if err := client.RequestPosition(context.Background(), tripID, driverID); err != nil {
		t.Fatalf("request position: %v", err)
	}

	srv.mu.Lock()
	defer srv.mu.Unlock()
	if srv.request.GetRecipientId() != driverID.String() {
		t.Errorf("recipient = %q, want %s", srv.request.GetRecipientId(), driverID)
	}
	if srv.request.GetKind() != pushv1.PushKind_PUSH_KIND_REQUEST_POSITION {
		t.Errorf("kind = %v", srv.request.GetKind())
	}
	if srv.request.GetData()["trip_id"] != tripID.String() {
		t.Errorf("data = %v, want trip_id %s", srv.request.GetData(), tripID)
	}
	if srv.request.GetRequestId() == "" {
		t.Error("request_id is empty")
	}
}

func TestClient_InjectsTraceparent(t *testing.T) {
	traceID := trace.TraceID{1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14, 15, 16}
	spanID := trace.SpanID{1, 2, 3, 4, 5, 6, 7, 8}
	want := "00-" + traceID.String() + "-" + spanID.String() + "-01"

	got := make(chan string, 1)
	srv := &testServer{handler: func(ctx context.Context, _ *pushv1.SendPushRequest) (*pushv1.SendPushResponse, error) {
		md, _ := metadata.FromIncomingContext(ctx)
		values := md.Get("traceparent")
		if len(values) > 0 {
			got <- values[0]
		} else {
			got <- ""
		}
		return &pushv1.SendPushResponse{}, nil
	}}
	addr := startServer(t, srv)

	client, err := push.New(addr, time.Second, nil, nil)
	if err != nil {
		t.Fatalf("new client: %v", err)
	}
	defer client.Close()

	sc := trace.NewSpanContext(trace.SpanContextConfig{
		TraceID:    traceID,
		SpanID:     spanID,
		TraceFlags: trace.FlagsSampled,
	})
	ctx := trace.ContextWithSpanContext(context.Background(), sc)

	if err := client.RequestPosition(ctx, uuid.New(), uuid.New()); err != nil {
		t.Fatalf("request position: %v", err)
	}
	if traceparent := <-got; traceparent != want {
		t.Fatalf("traceparent = %q, want %q", traceparent, want)
	}
}

func TestClient_StatusCode(t *testing.T) {
	for _, code := range []codes.Code{
		codes.Unavailable,
		codes.DeadlineExceeded,
		codes.ResourceExhausted,
		codes.Internal,
	} {
		t.Run(code.String(), func(t *testing.T) {
			srv := &testServer{handler: func(context.Context, *pushv1.SendPushRequest) (*pushv1.SendPushResponse, error) {
				return nil, status.Error(code, "failed")
			}}
			addr := startServer(t, srv)

			metrics := &fakeMetrics{}
			client, err := push.New(addr, time.Second, nil, metrics)
			if err != nil {
				t.Fatalf("new client: %v", err)
			}
			defer client.Close()

			err = client.RequestPosition(context.Background(), uuid.New(), uuid.New())
			if status.Code(err) != code {
				t.Fatalf("code = %v, want %v (error %v)", status.Code(err), code, err)
			}
			if metrics.code != strconv.Itoa(int(code)) {
				t.Errorf("metric code = %q, want %d", metrics.code, code)
			}
		})
	}
}

func TestClient_Timeout(t *testing.T) {
	release := make(chan struct{})
	srv := &testServer{handler: func(ctx context.Context, _ *pushv1.SendPushRequest) (*pushv1.SendPushResponse, error) {
		<-ctx.Done()
		close(release)
		return nil, ctx.Err()
	}}
	addr := startServer(t, srv)

	client, err := push.New(addr, 20*time.Millisecond, nil, nil)
	if err != nil {
		t.Fatalf("new client: %v", err)
	}
	defer client.Close()

	err = client.RequestPosition(context.Background(), uuid.New(), uuid.New())
	if status.Code(err) != codes.DeadlineExceeded {
		t.Fatalf("code = %v, want DeadlineExceeded (error %v)", status.Code(err), err)
	}
	<-release
}

type fakeMetrics struct {
	code string
}

func (m *fakeMetrics) RPC(_ context.Context, _, code string, _ time.Duration) {
	m.code = code
}
