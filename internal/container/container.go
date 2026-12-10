package container

import (
	"context"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Vllad3/tripgo-avito/internal/config"
	"github.com/Vllad3/tripgo-avito/internal/consumer/tripcommands"
	"github.com/Vllad3/tripgo-avito/internal/events/tripcompleted"
	"github.com/Vllad3/tripgo-avito/internal/gateway/push"
	grpcserver "github.com/Vllad3/tripgo-avito/internal/grpc/server"
	tripgrpc "github.com/Vllad3/tripgo-avito/internal/grpc/trip"
	grpcaddposition "github.com/Vllad3/tripgo-avito/internal/grpc/trip/addposition"
	grpccreate "github.com/Vllad3/tripgo-avito/internal/grpc/trip/create"
	grpcfinish "github.com/Vllad3/tripgo-avito/internal/grpc/trip/finish"
	grpcget "github.com/Vllad3/tripgo-avito/internal/grpc/trip/get"
	grpclistpositions "github.com/Vllad3/tripgo-avito/internal/grpc/trip/listpositions"
	"github.com/Vllad3/tripgo-avito/internal/http/domainerror"
	"github.com/Vllad3/tripgo-avito/internal/http/health"
	"github.com/Vllad3/tripgo-avito/internal/http/router"
	"github.com/Vllad3/tripgo-avito/internal/http/server"
	createhttp "github.com/Vllad3/tripgo-avito/internal/http/trip/create"
	finishhttp "github.com/Vllad3/tripgo-avito/internal/http/trip/finish"
	gethttp "github.com/Vllad3/tripgo-avito/internal/http/trip/get"
	positionlisthttp "github.com/Vllad3/tripgo-avito/internal/http/trip/position/list"
	positionsavehttp "github.com/Vllad3/tripgo-avito/internal/http/trip/position/save"
	"github.com/Vllad3/tripgo-avito/internal/infra/kafka"
	"github.com/Vllad3/tripgo-avito/internal/infra/postgres"
	"github.com/Vllad3/tripgo-avito/internal/infra/postgres/transaction"
	"github.com/Vllad3/tripgo-avito/internal/infra/telemetry"
	triprepo "github.com/Vllad3/tripgo-avito/internal/repository/trip"
	createuc "github.com/Vllad3/tripgo-avito/internal/usecase/trip/create"
	finishuc "github.com/Vllad3/tripgo-avito/internal/usecase/trip/finish"
	getuc "github.com/Vllad3/tripgo-avito/internal/usecase/trip/get"
	positionlistuc "github.com/Vllad3/tripgo-avito/internal/usecase/trip/position/list"
	positionsaveuc "github.com/Vllad3/tripgo-avito/internal/usecase/trip/position/save"
	positionsworker "github.com/Vllad3/tripgo-avito/internal/worker/positions"
)

type Container struct {
	log          *slog.Logger
	tel          *telemetry.Telemetry
	pool         *pgxpool.Pool
	push         *push.Client
	producer     *kafka.Producer
	worker       *positionsworker.Worker
	consumer     *tripcommands.Consumer
	server       *http.Server
	grpcServer   *grpcserver.Server
	grpcListener net.Listener
}

func New(ctx context.Context, cfg *config.Config) (*Container, error) {
	log, err := telemetry.NewLogger(os.Stdout, cfg.LogLevel)
	if err != nil {
		return nil, fmt.Errorf("create logger: %w", err)
	}

	tel, err := telemetry.Setup(ctx, log)
	if err != nil {
		return nil, fmt.Errorf("setup telemetry: %w", err)
	}

	c := &Container{log: log, tel: tel}

	if err := c.build(ctx, cfg); err != nil {
		closeCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), cfg.ShutdownTimeout)
		defer cancel()
		c.Close(closeCtx)
		return nil, err
	}

	return c, nil
}

func (c *Container) build(ctx context.Context, cfg *config.Config) error {
	pool, err := postgres.NewPool(ctx, postgres.Config{
		URL:             cfg.DatabaseURL,
		MaxConns:        cfg.DatabaseMaxConns,
		MinConns:        cfg.DatabaseMinConns,
		MaxConnLifetime: cfg.DatabaseMaxConnLifetime,
		ConnectTimeout:  cfg.DatabaseConnectTimeout,
	}, c.tel.TracerProvider(), c.tel.MeterProvider())
	if err != nil {
		return fmt.Errorf("connect to postgres: %w", err)
	}
	c.pool = pool

	httpMetrics, err := telemetry.NewHTTPMetrics(c.tel.MeterProvider())
	if err != nil {
		return fmt.Errorf("create http metrics: %w", err)
	}
	tripMetrics, err := telemetry.NewTripMetrics(c.tel.MeterProvider())
	if err != nil {
		return fmt.Errorf("create trip metrics: %w", err)
	}
	positionMetrics, err := telemetry.NewPositionMetrics(c.tel.MeterProvider())
	if err != nil {
		return fmt.Errorf("create position metrics: %w", err)
	}
	workerMetrics, err := telemetry.NewPositionWorkerMetrics(c.tel.MeterProvider())
	if err != nil {
		return fmt.Errorf("create position worker metrics: %w", err)
	}
	rpcServerMetrics, err := telemetry.NewRPCServerMetrics(c.tel.MeterProvider())
	if err != nil {
		return fmt.Errorf("create grpc server metrics: %w", err)
	}
	rpcClientMetrics, err := telemetry.NewRPCClientMetrics(c.tel.MeterProvider())
	if err != nil {
		return fmt.Errorf("create grpc client metrics: %w", err)
	}
	eventMetrics, err := telemetry.NewEventMetrics(c.tel.MeterProvider())
	if err != nil {
		return fmt.Errorf("create event metrics: %w", err)
	}
	commandMetrics, err := telemetry.NewCommandMetrics(c.tel.MeterProvider())
	if err != nil {
		return fmt.Errorf("create command metrics: %w", err)
	}

	tx := transaction.New(pool, cfg.DatabaseQueryTimeout)
	repo := triprepo.New(pool, cfg.DatabaseQueryTimeout)
	errs := domainerror.NewWriter(c.log)

	pushClient, err := push.New(cfg.PushGRPCAddr, cfg.PushRequestTimeout, c.tel.TracerProvider(), rpcClientMetrics)
	if err != nil {
		return fmt.Errorf("create push gateway: %w", err)
	}
	c.push = pushClient

	worker, err := positionsworker.New(
		repo,
		pushClient,
		positionsworker.Config{
			CheckInterval:  cfg.PositionCheckInterval,
			StaleAfter:     cfg.PositionStaleAfter,
			Workers:        cfg.PositionWorkers,
			QueueSize:      cfg.PositionQueueSize,
			RequestTimeout: cfg.PushRequestTimeout,
		},
		positionsworker.Options{
			Log:            c.log,
			Metrics:        workerMetrics,
			TracerProvider: c.tel.TracerProvider(),
		},
	)
	if err != nil {
		return fmt.Errorf("create position worker: %w", err)
	}
	c.worker = worker
	workerMetrics.ObserveQueueSize(worker.QueueSize)

	producer, err := kafka.NewProducer(cfg.BrokerBrokers, cfg.KafkaRequestTimeout)
	if err != nil {
		return fmt.Errorf("create kafka producer: %w", err)
	}
	c.producer = producer

	eventPublisher := tripcompleted.NewPublisher(
		producer,
		cfg.TripEventsTopic,
		c.log,
		eventMetrics,
		time.Now,
		uuid.New,
	)

	createUC := createuc.New(repo, repo, tx, c.log, tripMetrics, time.Now, uuid.New)
	finishUC := finishuc.New(repo, repo, tx, c.log, tripMetrics, time.Now)
	finishWithEvents := tripcompleted.NewFinishUseCase(finishUC, eventPublisher)
	getUC := getuc.New(repo)
	savePositionUC := positionsaveuc.New(repo, tx, worker, c.log, positionMetrics, time.Now)
	listPositionsUC := positionlistuc.New(repo, repo)

	handler, err := router.New(
		createhttp.New(createUC, errs),
		gethttp.New(getUC, errs),
		finishhttp.New(finishWithEvents, errs),
		positionsavehttp.New(savePositionUC, errs),
		positionlisthttp.New(listPositionsUC, errs),
		health.New(pool, cfg.DatabaseQueryTimeout, c.log),
		router.Options{
			Log:             c.log,
			TracerProvider:  c.tel.TracerProvider(),
			RequestDuration: httpMetrics.RequestDuration,
			ActiveRequests:  httpMetrics.ActiveRequests,
		},
	)
	if err != nil {
		return fmt.Errorf("build router: %w", err)
	}

	c.server = server.New(cfg.HTTPAddr, server.Timeouts{
		ReadHeader: cfg.HTTPReadHeaderTimeout,
		Read:       cfg.HTTPReadTimeout,
		Write:      cfg.HTTPWriteTimeout,
		Idle:       cfg.HTTPIdleTimeout,
	}, handler)

	grpcService := tripgrpc.New(
		grpccreate.New(createUC),
		grpcget.New(getUC),
		grpcfinish.New(finishWithEvents),
		grpcaddposition.New(savePositionUC),
		grpclistpositions.New(listPositionsUC),
	)
	c.grpcServer = grpcserver.New(
		grpcService,
		c.log,
		c.tel.TracerProvider(),
		rpcServerMetrics,
	)

	listener, err := net.Listen("tcp", cfg.GRPCAddr)
	if err != nil {
		return fmt.Errorf("listen grpc: %w", err)
	}
	c.grpcListener = listener

	kafkaConsumer, err := kafka.NewConsumer(
		cfg.BrokerBrokers,
		cfg.ConsumerGroup,
		cfg.TripCommandsTopic,
		cfg.KafkaRequestTimeout,
	)
	if err != nil {
		return fmt.Errorf("create kafka consumer: %w", err)
	}

	consumerHandler := tripcommands.NewHandler(repo, tx, createUC, uuid.New)
	consumer, err := tripcommands.NewConsumer(
		kafkaConsumer,
		consumerHandler,
		producer,
		tripcommands.Config{
			Topic:           cfg.TripCommandsTopic,
			DeadLetterTopic: cfg.TripCommandsDLQTopic,
			Workers:         cfg.ConsumerWorkers,
			ProcessTimeout:  cfg.ConsumerProcessTimeout,
		},
		tripcommands.Options{
			Log:     c.log,
			Metrics: commandMetrics,
			Now:     time.Now,
		},
	)
	if err != nil {
		kafkaConsumer.Close()
		return fmt.Errorf("create trip commands consumer: %w", err)
	}
	c.consumer = consumer

	return nil
}

func (c *Container) Logger() *slog.Logger {
	return c.log
}

func (c *Container) Server() *http.Server {
	return c.server
}

func (c *Container) GRPCServer() *grpcserver.Server {
	return c.grpcServer
}

func (c *Container) GRPCListener() net.Listener {
	return c.grpcListener
}

func (c *Container) Start() {
	if c.worker != nil {
		c.worker.Start(context.Background())
	}
	if c.consumer != nil {
		c.consumer.Start(context.Background())
	}
}

func (c *Container) Close(ctx context.Context) {
	if c.consumer != nil {
		if err := c.consumer.Stop(ctx); err != nil {
			c.log.Warn("trip commands consumer shutdown failed", slog.Any("error", err))
		}
		c.consumer.Close()
	}
	if c.worker != nil {
		if err := c.worker.Stop(ctx); err != nil {
			c.log.Warn("position worker shutdown failed", slog.Any("error", err))
		}
	}
	if c.grpcListener != nil {
		_ = c.grpcListener.Close()
	}
	if c.producer != nil {
		c.producer.Close()
	}
	if c.push != nil {
		c.push.Close()
	}
	if c.pool != nil {
		c.pool.Close()
	}
	if err := c.tel.Shutdown(ctx); err != nil {
		c.log.Warn("telemetry shutdown failed", slog.Any("error", err))
	}
}
