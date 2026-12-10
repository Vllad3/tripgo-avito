package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"

	"google.golang.org/grpc"

	"github.com/Vllad3/tripgo-avito/internal/config"
	"github.com/Vllad3/tripgo-avito/internal/container"
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run() error {
	cfg, err := config.Load()
	if err != nil {
		return fmt.Errorf("load config: %w", err)
	}

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	c, err := container.New(ctx, cfg)
	if err != nil {
		return err
	}

	c.Start()

	log := c.Logger()
	srv := c.Server()
	grpcServer := c.GRPCServer()
	grpcListener := c.GRPCListener()

	serverErr := make(chan error, 2)
	go func() {
		log.Info("http server starting", slog.String("addr", cfg.HTTPAddr))
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			serverErr <- fmt.Errorf("http server: %w", err)
		}
	}()
	go func() {
		log.Info("grpc server starting", slog.String("addr", cfg.GRPCAddr))
		if err := grpcServer.GRPC().Serve(grpcListener); err != nil && !errors.Is(err, grpc.ErrServerStopped) {
			serverErr <- fmt.Errorf("grpc server: %w", err)
		}
	}()

	var runErr error
	select {
	case <-ctx.Done():
		log.Info("shutdown signal received")
	case runErr = <-serverErr:
		log.Error("server failed", slog.Any("error", runErr))
	}

	shutdownCtx, cancel := context.WithTimeout(context.Background(), cfg.ShutdownTimeout)
	defer cancel()

	defer c.Close(shutdownCtx)

	grpcServer.SetServing(false)
	grpcDone := make(chan struct{})
	go func() {
		grpcServer.GRPC().GracefulStop()
		close(grpcDone)
	}()

	if err := srv.Shutdown(shutdownCtx); err != nil {
		runErr = errors.Join(runErr, fmt.Errorf("http graceful shutdown: %w", err))
	}

	select {
	case <-grpcDone:
	case <-shutdownCtx.Done():
		grpcServer.GRPC().Stop()
		runErr = errors.Join(runErr, fmt.Errorf("grpc graceful shutdown: %w", shutdownCtx.Err()))
	}

	log.Info("server stopped")
	return runErr
}
