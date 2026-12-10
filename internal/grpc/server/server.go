package server

import (
	"context"
	"log/slog"
	"time"

	"go.opentelemetry.io/otel/trace"
	"google.golang.org/grpc"
	"google.golang.org/grpc/health"
	healthv1 "google.golang.org/grpc/health/grpc_health_v1"
	"google.golang.org/grpc/reflection"

	tripv1 "github.com/Vllad3/tripgo-avito/internal/generated/trip/v1"
	"github.com/Vllad3/tripgo-avito/internal/grpc/interceptor"
)

type metrics interface {
	RPC(ctx context.Context, method, code string, duration time.Duration)
}

type Server struct {
	grpc   *grpc.Server
	health *health.Server
}

func New(
	service tripv1.TripServiceServer,
	log *slog.Logger,
	tp trace.TracerProvider,
	metrics metrics,
) *Server {
	grpcServer := grpc.NewServer(grpc.ChainUnaryInterceptor(
		interceptor.Tracing(tp),
		interceptor.Logging(log),
		interceptor.Metrics(metrics),
		interceptor.Recover(log),
	))

	healthServer := health.NewServer()
	healthv1.RegisterHealthServer(grpcServer, healthServer)
	tripv1.RegisterTripServiceServer(grpcServer, service)
	reflection.Register(grpcServer)

	return &Server{grpc: grpcServer, health: healthServer}
}

func (s *Server) SetServing(serving bool) {
	status := healthv1.HealthCheckResponse_NOT_SERVING
	if serving {
		status = healthv1.HealthCheckResponse_SERVING
	}
	s.health.SetServingStatus("", status)
	s.health.SetServingStatus(tripv1.TripService_ServiceDesc.ServiceName, status)
}

func (s *Server) GRPC() *grpc.Server {
	return s.grpc
}
