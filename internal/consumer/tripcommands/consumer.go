package tripcommands

import (
	"context"
	"fmt"
	"log/slog"
	"sort"
	"strconv"
	"sync"
	"sync/atomic"
	"time"

	"github.com/Vllad3/tripgo-avito/internal/infra/kafka"
)

type Consumer struct {
	client  messageConsumer
	handler commandHandler
	dlq     deadLetterPublisher
	metrics metrics
	cfg     Config
	log     *slog.Logger
	now     func() time.Time

	runCtx    context.Context
	cancel    context.CancelFunc
	wg        sync.WaitGroup
	started   atomic.Bool
	startOnce sync.Once
	stopOnce  sync.Once
}

func NewConsumer(
	client messageConsumer,
	handler commandHandler,
	dlq deadLetterPublisher,
	cfg Config,
	opts Options,
) (*Consumer, error) {
	switch {
	case cfg.Topic == "":
		return nil, fmt.Errorf("consumer topic must not be empty")
	case cfg.DeadLetterTopic == "":
		return nil, fmt.Errorf("consumer dlq topic must not be empty")
	case cfg.Workers <= 0:
		return nil, fmt.Errorf("consumer workers must be greater than 0")
	case cfg.ProcessTimeout <= 0:
		return nil, fmt.Errorf("consumer process timeout must be greater than 0")
	}

	log := opts.Log
	if log == nil {
		log = slog.Default()
	}
	now := opts.Now
	if now == nil {
		now = time.Now
	}
	met := opts.Metrics
	if met == nil {
		met = noopMetrics{}
	}

	return &Consumer{
		client:  client,
		handler: handler,
		dlq:     dlq,
		metrics: met,
		cfg:     cfg,
		log:     log,
		now:     now,
	}, nil
}

func (c *Consumer) Start(ctx context.Context) {
	c.startOnce.Do(func() {
		c.runCtx, c.cancel = context.WithCancel(context.WithoutCancel(ctx))
		c.started.Store(true)
		c.wg.Add(1)
		go c.run()
		c.log.Info("trip commands consumer started",
			slog.String("topic", c.cfg.Topic),
			slog.String("dlq_topic", c.cfg.DeadLetterTopic),
			slog.Int("workers", c.cfg.Workers))
	})
}

func (c *Consumer) Stop(ctx context.Context) error {
	if !c.started.Load() {
		return nil
	}

	var err error
	c.stopOnce.Do(func() {
		c.cancel()

		done := make(chan struct{})
		go func() {
			c.wg.Wait()
			close(done)
		}()

		select {
		case <-done:
			c.log.Info("trip commands consumer stopped")
		case <-ctx.Done():
			err = ctx.Err()
			c.log.Warn("trip commands consumer stop timed out", slog.Any("error", err))
		}
	})
	return err
}

func (c *Consumer) Close() {
	if c.client != nil {
		c.client.Close()
	}
}

func (c *Consumer) run() {
	defer c.wg.Done()

	c.updateLag()
	for {
		messages, err := c.client.Poll(c.runCtx)
		if err != nil {
			// Poll возвращает управление и при отмене контекста, но всё
			// равно регистрирует активного poller'а: без AllowRebalance
			// Close зависнет на ожидании ребаланса.
			c.client.AllowRebalance()
			if c.runCtx.Err() != nil {
				return
			}
			c.log.Warn("trip commands poll failed", slog.Any("error", err))
			continue
		}
		if len(messages) == 0 {
			c.client.AllowRebalance()
			continue
		}

		c.process(messages)
		c.client.AllowRebalance()
		c.updateLag()
	}
}

func (c *Consumer) process(messages []kafka.Message) {
	partitions := make(map[int32][]kafka.Message)
	for _, message := range messages {
		partitions[message.Partition] = append(partitions[message.Partition], message)
	}

	sem := make(chan struct{}, c.cfg.Workers)
	var wg sync.WaitGroup
	for _, partitionMessages := range partitions {
		sort.Slice(partitionMessages, func(i, j int) bool {
			return partitionMessages[i].Offset < partitionMessages[j].Offset
		})

		wg.Add(1)
		go func(messages []kafka.Message) {
			defer wg.Done()

			select {
			case sem <- struct{}{}:
				defer func() { <-sem }()
			case <-c.runCtx.Done():
				return
			}
			c.processPartition(messages)
		}(partitionMessages)
	}
	wg.Wait()
}

func (c *Consumer) processPartition(messages []kafka.Message) {
	for _, message := range messages {
		if !c.processMessage(message) {
			return
		}
	}

	ctx, cancel := context.WithTimeout(context.WithoutCancel(c.runCtx), c.cfg.ProcessTimeout)
	defer cancel()
	if err := c.client.Commit(ctx, messages); err != nil {
		c.log.Error("failed to commit trip commands offsets", slog.Any("error", err))
	}
}

func (c *Consumer) processMessage(message kafka.Message) bool {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(c.runCtx), c.cfg.ProcessTimeout)
	defer cancel()

	command, err := ParseCommand(message.Value)
	if err != nil {
		return c.moveToDLQ(ctx, message, "invalid_message", err)
	}

	result, err := c.handler.Handle(ctx, command)
	if err != nil {
		return c.moveToDLQ(ctx, message, "processing_error", err)
	}

	c.metrics.CommandConsumed(ctx, result)
	return true
}

func (c *Consumer) moveToDLQ(ctx context.Context, message kafka.Message, reason string, cause error) bool {
	headers := make([]kafka.Header, 0, len(message.Headers)+6)
	headers = append(headers, message.Headers...)
	headers = append(headers,
		kafka.Header{Key: "dlq.reason", Value: []byte(reason)},
		kafka.Header{Key: "dlq.error", Value: []byte(cause.Error())},
		kafka.Header{Key: "dlq.original_topic", Value: []byte(message.Topic)},
		kafka.Header{Key: "dlq.original_partition", Value: []byte(strconv.FormatInt(int64(message.Partition), 10))},
		kafka.Header{Key: "dlq.original_offset", Value: []byte(strconv.FormatInt(message.Offset, 10))},
		kafka.Header{Key: "dlq.occurred_at", Value: []byte(c.now().UTC().Format(time.RFC3339))},
	)

	err := c.dlq.Publish(ctx, kafka.Message{
		Topic:   c.cfg.DeadLetterTopic,
		Key:     message.Key,
		Value:   message.Value,
		Headers: headers,
	})
	if err != nil {
		c.log.Error("failed to publish trip command to dlq",
			slog.String("topic", message.Topic),
			slog.Int("partition", int(message.Partition)),
			slog.Int64("offset", message.Offset),
			slog.Any("error", err))
		return false
	}

	c.metrics.CommandConsumed(ctx, "dlq")
	c.log.Error("trip command moved to dlq",
		slog.String("reason", reason),
		slog.String("topic", message.Topic),
		slog.Int("partition", int(message.Partition)),
		slog.Int64("offset", message.Offset),
		slog.Any("error", cause))
	return true
}

func (c *Consumer) updateLag() {
	ctx, cancel := context.WithTimeout(c.runCtx, c.cfg.ProcessTimeout)
	defer cancel()

	lag, err := c.client.Lag(ctx)
	if err != nil {
		c.log.Warn("failed to read consumer group lag", slog.Any("error", err))
		return
	}
	c.metrics.ConsumerLag(ctx, lag)
}

type noopMetrics struct{}

func (noopMetrics) CommandConsumed(context.Context, string) {}
func (noopMetrics) ConsumerLag(context.Context, int64)      {}
