package kafka

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/segmentio/kafka-go"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const testCommandsTopic = "trip.commands.v1"

type fakeMessageReader struct {
	ch        chan kafka.Message
	mu        sync.Mutex
	committed []kafka.Message
	closed    bool
}

func (f *fakeMessageReader) FetchMessage(ctx context.Context) (kafka.Message, error) {
	select {
	case msg := <-f.ch:
		return msg, nil
	case <-ctx.Done():
		return kafka.Message{}, ctx.Err()
	}
}

func (f *fakeMessageReader) CommitMessages(_ context.Context, msgs ...kafka.Message) error {
	f.mu.Lock()
	f.committed = append(f.committed, msgs...)
	f.mu.Unlock()
	return nil
}

func (f *fakeMessageReader) Close() error {
	f.mu.Lock()
	f.closed = true
	f.mu.Unlock()
	return nil
}

func (f *fakeMessageReader) committedOffsets() map[int][]int64 {
	f.mu.Lock()
	defer f.mu.Unlock()
	res := make(map[int][]int64)
	for _, m := range f.committed {
		res[m.Partition] = append(res[m.Partition], m.Offset)
	}
	return res
}

type funcHandler struct {
	fn func(ctx context.Context, msg kafka.Message) error
}

func (h *funcHandler) Handle(ctx context.Context, msg kafka.Message) error {
	return h.fn(ctx, msg)
}

func TestConsumer_HaltsFailedPartitionWithoutAdvancingOffset(t *testing.T) {
	t.Parallel()

	reader := &fakeMessageReader{ch: make(chan kafka.Message, 4)}
	p0m0Handled := make(chan struct{})
	p1m0Committed := make(chan struct{})

	var mu sync.Mutex
	var handled []kafka.Message

	c := &Consumer{
		reader:       reader,
		workersCount: 2,
		handler: &funcHandler{
			fn: func(_ context.Context, msg kafka.Message) error {
				mu.Lock()
				handled = append(handled, msg)
				mu.Unlock()

				if msg.Partition == 0 && msg.Offset == 0 {
					close(p0m0Handled)
					return errors.New("dlq unavailable")
				}
				if msg.Partition == 1 && msg.Offset == 0 {
					defer close(p1m0Committed)
				}
				return nil
			},
		},
		haltedPartitions: make(map[int]bool),
	}

	c.Start()

	reader.ch <- kafka.Message{Topic: testCommandsTopic, Partition: 0, Offset: 0}
	<-p0m0Handled

	require.Eventually(t, func() bool {
		return c.isPartitionHalted(0)
	}, time.Second, time.Millisecond)

	// Второе сообщение в упавшей партиции 0 не должно обрабатываться и коммититься.
	reader.ch <- kafka.Message{Topic: testCommandsTopic, Partition: 0, Offset: 1}
	// Сообщение в другой партиции 1 должно продолжиться и закоммититься.
	reader.ch <- kafka.Message{Topic: testCommandsTopic, Partition: 1, Offset: 0}

	select {
	case <-p1m0Committed:
	case <-time.After(2 * time.Second):
		t.Fatal("partition 1 message was not processed")
	}

	require.Eventually(t, func() bool {
		return len(reader.committedOffsets()[1]) == 1
	}, time.Second, time.Millisecond)

	stopCtx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	require.NoError(t, c.Stop(stopCtx))

	offsets := reader.committedOffsets()
	assert.Empty(t, offsets[0])
	assert.Equal(t, []int64{0}, offsets[1])

	mu.Lock()
	for _, m := range handled {
		assert.False(t, m.Partition == 0 && m.Offset == 1, "offset 1 of halted partition 0 must not be handled")
	}
	mu.Unlock()
}

func TestConsumer_StopRespectsShutdownContext(t *testing.T) {
	t.Parallel()

	reader := &fakeMessageReader{ch: make(chan kafka.Message, 1)}
	entered := make(chan struct{})

	c := &Consumer{
		reader:       reader,
		workersCount: 1,
		handler: &funcHandler{
			fn: func(ctx context.Context, _ kafka.Message) error {
				close(entered)
				<-ctx.Done()
				return ctx.Err()
			},
		},
		haltedPartitions: make(map[int]bool),
	}

	c.Start()
	reader.ch <- kafka.Message{Topic: testCommandsTopic, Partition: 0, Offset: 0}
	<-entered

	stopCtx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()

	err := c.Stop(stopCtx)
	assert.ErrorIs(t, err, context.DeadlineExceeded)
	assert.Empty(t, reader.committedOffsets()[0])
	assert.True(t, reader.closed)
}

func TestCalculateGroupLag(t *testing.T) {
	t.Parallel()

	// Накопилась очередь: 20 сообщений, ничего не подтверждено (-1 от Kafka).
	assert.Equal(t, int64(20), calculateGroupLag(
		map[int]int64{0: 20},
		map[int]int64{0: -1},
	))

	// Несколько партиций, обработка остановилась.
	assert.Equal(t, int64(25), calculateGroupLag(
		map[int]int64{0: 20, 1: 15},
		map[int]int64{0: 5, 1: 5},
	))

	// Всё обработано и подтверждено.
	assert.Equal(t, int64(0), calculateGroupLag(
		map[int]int64{0: 20, 1: 15},
		map[int]int64{0: 20, 1: 15},
	))
}
