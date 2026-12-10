package kafka

import (
	"context"
	"log/slog"
	"sync"
	"time"

	"github.com/segmentio/kafka-go"
)

type MessageHandler interface {
	Handle(ctx context.Context, msg kafka.Message) error
}

type Consumer struct {
	reader       *kafka.Reader
	handler      MessageHandler
	logger       *slog.Logger
	workersCount int

	cancel context.CancelFunc
	done   chan struct{}
}

func NewConsumer(brokers []string, groupID, topic string, workersCount int, handler MessageHandler, logger *slog.Logger) *Consumer {
	if workersCount <= 0 {
		workersCount = 4
	}

	reader := kafka.NewReader(kafka.ReaderConfig{
		Brokers:        brokers,
		GroupID:        groupID,
		Topic:          topic,
		CommitInterval: 0,
		MinBytes:       1,
		MaxBytes:       10e6,
	})

	return &Consumer{
		reader:       reader,
		handler:      handler,
		logger:       logger,
		workersCount: workersCount,
	}
}

func (c *Consumer) Start() {
	ctx, cancel := context.WithCancel(context.Background())
	c.cancel = cancel
	c.done = make(chan struct{})

	workerChans := make([]chan kafka.Message, c.workersCount)
	var workersWg sync.WaitGroup

	for i := 0; i < c.workersCount; i++ {
		ch := make(chan kafka.Message, 16)
		workerChans[i] = ch
		workersWg.Add(1)
		go func(messages <-chan kafka.Message) {
			defer workersWg.Done()
			for msg := range messages {
				c.processMessage(msg)
			}
		}(ch)
	}

	go func() {
		defer close(c.done)
		defer func() {
			for _, ch := range workerChans {
				close(ch)
			}
			workersWg.Wait()
		}()

		for {
			msg, err := c.reader.FetchMessage(ctx)
			if err != nil {
				if ctx.Err() != nil {
					return
				}
				if c.logger != nil {
					c.logger.ErrorContext(ctx, "kafka fetch message failed", slog.Any("error", err))
				}
				select {
				case <-ctx.Done():
					return
				case <-time.After(time.Second):
					continue
				}
			}

			idx := msg.Partition % len(workerChans)
			if idx < 0 {
				idx = -idx
			}

			select {
			case workerChans[idx] <- msg:
			case <-ctx.Done():
				return
			}
		}
	}()
}

func (c *Consumer) processMessage(msg kafka.Message) {
	ctx := context.Background()

	if err := c.handler.Handle(ctx, msg); err != nil {
		if c.logger != nil {
			c.logger.ErrorContext(ctx, "kafka message handling failed without commit",
				slog.String("topic", msg.Topic),
				slog.Int("partition", msg.Partition),
				slog.Int64("offset", msg.Offset),
				slog.Any("error", err),
			)
		}
		return
	}

	if err := c.reader.CommitMessages(ctx, msg); err != nil && c.logger != nil {
		c.logger.ErrorContext(ctx, "kafka commit offset failed",
			slog.String("topic", msg.Topic),
			slog.Int("partition", msg.Partition),
			slog.Int64("offset", msg.Offset),
			slog.Any("error", err),
		)
	}
}

func (c *Consumer) Stop() error {
	if c.cancel != nil {
		c.cancel()
	}
	if c.done != nil {
		<-c.done
	}
	if c.reader != nil {
		return c.reader.Close()
	}
	return nil
}

func (c *Consumer) Lag() int64 {
	if c.reader == nil {
		return 0
	}
	return c.reader.Stats().Lag
}
