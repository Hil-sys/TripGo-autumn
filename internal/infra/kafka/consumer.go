package kafka

import (
	"context"
	"fmt"
	"log/slog"
	"sync"
	"sync/atomic"
	"time"

	"github.com/segmentio/kafka-go"
)

type MessageHandler interface {
	Handle(ctx context.Context, msg kafka.Message) error
}

type messageReader interface {
	FetchMessage(ctx context.Context) (kafka.Message, error)
	CommitMessages(ctx context.Context, msgs ...kafka.Message) error
	Close() error
}

type Consumer struct {
	reader       messageReader
	client       *kafka.Client
	groupID      string
	topic        string
	handler      MessageHandler
	logger       *slog.Logger
	workersCount int

	mu               sync.Mutex
	haltedPartitions map[int]bool
	lastLag          atomic.Int64

	fetchCancel  context.CancelFunc
	workerCancel context.CancelFunc
	done         chan struct{}
	stopOnce     sync.Once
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

	client := &kafka.Client{
		Addr:    kafka.TCP(brokers...),
		Timeout: 3 * time.Second,
	}

	return &Consumer{
		reader:           reader,
		client:           client,
		groupID:          groupID,
		topic:            topic,
		handler:          handler,
		logger:           logger,
		workersCount:     workersCount,
		haltedPartitions: make(map[int]bool),
	}
}

func (c *Consumer) Start() {
	fetchCtx, fetchCancel := context.WithCancel(context.Background())
	workerCtx, workerCancel := context.WithCancel(context.Background())

	c.fetchCancel = fetchCancel
	c.workerCancel = workerCancel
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
				c.processMessage(workerCtx, msg)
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
			msg, err := c.reader.FetchMessage(fetchCtx)
			if err != nil {
				if fetchCtx.Err() != nil {
					return
				}
				if c.logger != nil {
					c.logger.ErrorContext(fetchCtx, "kafka fetch message failed", slog.Any("error", err))
				}
				select {
				case <-fetchCtx.Done():
					return
				case <-time.After(time.Second):
					continue
				}
			}

			if c.isPartitionHalted(msg.Partition) {
				continue
			}

			idx := msg.Partition % len(workerChans)
			if idx < 0 {
				idx = -idx
			}

			select {
			case workerChans[idx] <- msg:
			case <-fetchCtx.Done():
				return
			}
		}
	}()
}

func (c *Consumer) processMessage(ctx context.Context, msg kafka.Message) {
	if c.isPartitionHalted(msg.Partition) {
		return
	}

	if err := c.handler.Handle(ctx, msg); err != nil {
		c.haltPartition(msg.Partition)
		if c.logger != nil {
			c.logger.ErrorContext(ctx, "kafka message handling failed; halting partition without commit",
				slog.String("topic", msg.Topic),
				slog.Int("partition", msg.Partition),
				slog.Int64("offset", msg.Offset),
				slog.Any("error", err),
			)
		}
		return
	}

	if err := c.reader.CommitMessages(ctx, msg); err != nil {
		c.haltPartition(msg.Partition)
		if c.logger != nil {
			c.logger.ErrorContext(ctx, "kafka commit offset failed; halting partition",
				slog.String("topic", msg.Topic),
				slog.Int("partition", msg.Partition),
				slog.Int64("offset", msg.Offset),
				slog.Any("error", err),
			)
		}
	}
}

func (c *Consumer) haltPartition(partition int) {
	c.mu.Lock()
	c.haltedPartitions[partition] = true
	c.mu.Unlock()
}

func (c *Consumer) isPartitionHalted(partition int) bool {
	c.mu.Lock()
	halted := c.haltedPartitions[partition]
	c.mu.Unlock()
	return halted
}

func (c *Consumer) Stop(ctx context.Context) error {
	var stopErr error
	c.stopOnce.Do(func() {
		if c.fetchCancel != nil {
			c.fetchCancel()
		}

		if c.done != nil {
			select {
			case <-c.done:
			case <-ctx.Done():
				if c.workerCancel != nil {
					c.workerCancel()
				}
				<-c.done
				stopErr = ctx.Err()
			}
		}

		if c.reader != nil {
			if err := c.reader.Close(); err != nil && stopErr == nil {
				stopErr = err
			}
		}
	})
	return stopErr
}

func (c *Consumer) Lag() int64 {
	if c.client == nil || c.topic == "" || c.groupID == "" {
		return c.lastLag.Load()
	}

	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()

	lag, err := c.fetchGroupLag(ctx)
	if err != nil {
		if c.logger != nil {
			c.logger.WarnContext(ctx, "failed to fetch kafka consumer group lag", slog.Any("error", err))
		}
		return c.lastLag.Load()
	}

	c.lastLag.Store(lag)
	return lag
}

func (c *Consumer) fetchGroupLag(ctx context.Context) (int64, error) {
	meta, err := c.client.Metadata(ctx, &kafka.MetadataRequest{
		Topics: []string{c.topic},
	})
	if err != nil {
		return 0, fmt.Errorf("fetch metadata: %w", err)
	}

	var partitions []int
	for _, t := range meta.Topics {
		if t.Name != c.topic {
			continue
		}
		for _, p := range t.Partitions {
			partitions = append(partitions, p.ID)
		}
	}
	if len(partitions) == 0 {
		return 0, nil
	}

	offsetReqs := make([]kafka.OffsetRequest, 0, len(partitions))
	for _, p := range partitions {
		offsetReqs = append(offsetReqs, kafka.LastOffsetOf(p))
	}

	listResp, err := c.client.ListOffsets(ctx, &kafka.ListOffsetsRequest{
		Topics: map[string][]kafka.OffsetRequest{
			c.topic: offsetReqs,
		},
	})
	if err != nil {
		return 0, fmt.Errorf("list offsets: %w", err)
	}

	fetchResp, err := c.client.OffsetFetch(ctx, &kafka.OffsetFetchRequest{
		GroupID: c.groupID,
		Topics: map[string][]int{
			c.topic: partitions,
		},
	})
	if err != nil {
		return 0, fmt.Errorf("offset fetch: %w", err)
	}

	highWatermarks := make(map[int]int64, len(partitions))
	for _, po := range listResp.Topics[c.topic] {
		highWatermarks[po.Partition] = po.LastOffset
	}

	committed := make(map[int]int64, len(partitions))
	for _, po := range fetchResp.Topics[c.topic] {
		committed[po.Partition] = po.CommittedOffset
	}

	return calculateGroupLag(highWatermarks, committed), nil
}

func calculateGroupLag(highWatermarks, committed map[int]int64) int64 {
	var total int64
	for partition, endOffset := range highWatermarks {
		comm := committed[partition]
		if comm < 0 {
			comm = 0
		}
		if diff := endOffset - comm; diff > 0 {
			total += diff
		}
	}
	return total
}
