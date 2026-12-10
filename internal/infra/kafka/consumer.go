package kafka

import (
	"context"
	"fmt"
	"time"

	"github.com/twmb/franz-go/pkg/kadm"
	"github.com/twmb/franz-go/pkg/kgo"
)

type Consumer struct {
	client *kgo.Client
	admin  *kadm.Client
	group  string
}

func NewConsumer(brokers []string, group, topic string, requestTimeout time.Duration) (*Consumer, error) {
	client, err := kgo.NewClient(
		kgo.SeedBrokers(brokers...),
		kgo.ClientID("trip-service"),
		kgo.ConsumerGroup(group),
		kgo.ConsumeTopics(topic),
		kgo.DisableAutoCommit(),
		kgo.BlockRebalanceOnPoll(),
		kgo.RequestTimeoutOverhead(requestTimeout),
	)
	if err != nil {
		return nil, fmt.Errorf("create kafka consumer: %w", err)
	}

	admin, err := kadm.NewOptClient(
		kgo.SeedBrokers(brokers...),
		kgo.ClientID("trip-service-lag"),
		kgo.RequestTimeoutOverhead(requestTimeout),
	)
	if err != nil {
		client.Close()
		return nil, fmt.Errorf("create kafka admin client: %w", err)
	}

	return &Consumer{client: client, admin: admin, group: group}, nil
}

func (c *Consumer) Poll(ctx context.Context) ([]Message, error) {
	fetches := c.client.PollFetches(ctx)
	if err := fetches.Err(); err != nil {
		return nil, fmt.Errorf("poll kafka: %w", err)
	}

	messages := make([]Message, 0, fetches.NumRecords())
	fetches.EachRecord(func(record *kgo.Record) {
		headers := make([]Header, 0, len(record.Headers))
		for _, header := range record.Headers {
			headers = append(headers, Header{Key: header.Key, Value: header.Value})
		}
		messages = append(messages, Message{
			Topic:     record.Topic,
			Partition: record.Partition,
			Offset:    record.Offset,
			Key:       record.Key,
			Value:     record.Value,
			Headers:   headers,
		})
	})
	return messages, nil
}

func (c *Consumer) Commit(ctx context.Context, messages []Message) error {
	records := make([]*kgo.Record, 0, len(messages))
	for _, message := range messages {
		records = append(records, &kgo.Record{
			Topic:     message.Topic,
			Partition: message.Partition,
			Offset:    message.Offset,
		})
	}
	if err := c.client.CommitRecords(ctx, records...); err != nil {
		return fmt.Errorf("commit kafka offsets: %w", err)
	}
	return nil
}

func (c *Consumer) AllowRebalance() {
	c.client.AllowRebalance()
}

func (c *Consumer) Lag(ctx context.Context) (int64, error) {
	lags, err := c.admin.Lag(ctx, c.group)
	if err != nil {
		return 0, fmt.Errorf("fetch consumer group lag: %w", err)
	}
	described, ok := lags[c.group]
	if !ok {
		return 0, fmt.Errorf("consumer group %q is missing from lag response", c.group)
	}
	if err := described.Error(); err != nil {
		return 0, fmt.Errorf("describe consumer group lag: %w", err)
	}
	return described.Lag.Total(), nil
}

func (c *Consumer) Close() {
	if c.client != nil {
		c.client.Close()
	}
	if c.admin != nil {
		c.admin.Close()
	}
}
