package positions_test

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/goleak"

	"github.com/Hil-sys/TripGo-autumn/internal/model"
	"github.com/Hil-sys/TripGo-autumn/internal/worker/positions"
)

const blockerTripID = "blocker"

func TestMain(m *testing.M) {
	goleak.VerifyTestMain(m)
}

type fakeTicker struct {
	ch chan time.Time
}

func newFakeTicker() *fakeTicker {
	return &fakeTicker{ch: make(chan time.Time, 1)}
}

func (f *fakeTicker) C() <-chan time.Time { return f.ch }
func (f *fakeTicker) Stop()               {}

func (f *fakeTicker) Tick() {
	f.ch <- time.Now()
}

type fakeMetrics struct {
	mu           sync.Mutex
	staleChecks  map[string]int
	pushRequests map[string]int
	durations    map[string]int
	staleCh      chan string
	reqCh        chan string
}

func newFakeMetrics() *fakeMetrics {
	return &fakeMetrics{
		staleChecks:  make(map[string]int),
		pushRequests: make(map[string]int),
		durations:    make(map[string]int),
		staleCh:      make(chan string, 100),
		reqCh:        make(chan string, 100),
	}
}

func (m *fakeMetrics) StaleCheck(_ context.Context, result string) {
	m.mu.Lock()
	m.staleChecks[result]++
	m.mu.Unlock()
	m.staleCh <- result
}

func (m *fakeMetrics) PositionRequest(_ context.Context, result string) {
	m.mu.Lock()
	m.pushRequests[result]++
	m.mu.Unlock()
	m.reqCh <- result
}

func (m *fakeMetrics) PositionRequestDuration(_ context.Context, result string, _ float64) {
	m.mu.Lock()
	m.durations[result]++
	m.mu.Unlock()
}

func (m *fakeMetrics) waitStale(t *testing.T, count int) {
	t.Helper()
	for i := 0; i < count; i++ {
		select {
		case <-m.staleCh:
		case <-time.After(3 * time.Second):
			t.Fatalf("timeout waiting for stale check metric %d/%d", i+1, count)
		}
	}
}

func (m *fakeMetrics) waitReq(t *testing.T, count int) {
	t.Helper()
	for i := 0; i < count; i++ {
		select {
		case <-m.reqCh:
		case <-time.After(3 * time.Second):
			t.Fatalf("timeout waiting for position request metric %d/%d", i+1, count)
		}
	}
}

type stubRepo struct {
	mu    sync.Mutex
	trips []model.StaleTrip
}

func (r *stubRepo) setTrips(trips []model.StaleTrip) {
	r.mu.Lock()
	r.trips = trips
	r.mu.Unlock()
}

func (r *stubRepo) ListStaleTrips(_ context.Context, _ time.Duration) ([]model.StaleTrip, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	res := make([]model.StaleTrip, len(r.trips))
	copy(res, r.trips)
	return res, nil
}

type funcPushClient struct {
	fn func(ctx context.Context, driverID, tripID string) error
}

func (f *funcPushClient) RequestPosition(ctx context.Context, driverID, tripID string) error {
	return f.fn(ctx, driverID, tripID)
}

func TestWorker_DeduplicationAndCancel(t *testing.T) {
	t.Parallel()

	ticker := newFakeTicker()
	metrics := newFakeMetrics()
	repo := &stubRepo{}

	enteredBlocker := make(chan struct{})
	releaseBlocker := make(chan struct{})

	var mu sync.Mutex
	var pushed []string

	push := &funcPushClient{
		fn: func(_ context.Context, _, tripID string) error {
			if tripID == blockerTripID {
				close(enteredBlocker)
				<-releaseBlocker
			}
			mu.Lock()
			pushed = append(pushed, tripID)
			mu.Unlock()
			return nil
		},
	}

	w := positions.NewWithTicker(
		positions.Config{
			CheckInterval: time.Minute,
			StaleAfter:    time.Minute,
			Workers:       1,
			QueueSize:     10,
			PushTimeout:   time.Second,
		},
		repo,
		push,
		metrics,
		nil,
		func(_ time.Duration) positions.Ticker { return ticker },
	)

	w.Start()
	defer func() {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		w.Stop(ctx)
	}()

	// 1. Занимаем единственного воркера задачей "blocker"
	repo.setTrips([]model.StaleTrip{{TripID: blockerTripID, DriverID: "d1"}})
	ticker.Tick()
	metrics.waitStale(t, 1)

	select {
	case <-enteredBlocker:
	case <-time.After(3 * time.Second):
		t.Fatal("worker did not start blocker task")
	}

	// 2. Ставим в очередь trip-cancel, пока воркер занят; blocker должен дать duplicate
	repo.setTrips([]model.StaleTrip{
		{TripID: blockerTripID, DriverID: "d1"},
		{TripID: "trip-cancel", DriverID: "d2"},
	})
	ticker.Tick()
	metrics.waitStale(t, 2)

	// 3. Повторный тик по trip-cancel должен дать duplicate
	repo.setTrips([]model.StaleTrip{{TripID: "trip-cancel", DriverID: "d2"}})
	ticker.Tick()
	metrics.waitStale(t, 1)

	// 4. Приходит координата по trip-cancel пока она ждёт в канале
	w.Cancel("trip-cancel")

	// 5. Разблокируем воркера и ждём обработки обеих задач
	close(releaseBlocker)
	metrics.waitReq(t, 2)

	metrics.mu.Lock()
	assert.Equal(t, 2, metrics.staleChecks["queued"])
	assert.Equal(t, 2, metrics.staleChecks["duplicate"])
	assert.Equal(t, 1, metrics.pushRequests["success"])
	assert.Equal(t, 1, metrics.pushRequests["cancelled"])
	assert.Equal(t, 1, metrics.durations["success"])
	assert.Equal(t, 0, metrics.durations["cancelled"])
	metrics.mu.Unlock()

	mu.Lock()
	assert.Equal(t, []string{blockerTripID}, pushed)
	mu.Unlock()
}

func TestWorker_QueueOverflowDropsWithoutBlocking(t *testing.T) {
	t.Parallel()

	ticker := newFakeTicker()
	metrics := newFakeMetrics()
	repo := &stubRepo{}

	enteredBlocker := make(chan struct{})
	releaseBlocker := make(chan struct{})

	push := &funcPushClient{
		fn: func(_ context.Context, _, tripID string) error {
			if tripID == blockerTripID {
				close(enteredBlocker)
				<-releaseBlocker
			}
			return nil
		},
	}

	w := positions.NewWithTicker(
		positions.Config{
			CheckInterval: time.Minute,
			StaleAfter:    time.Minute,
			Workers:       1,
			QueueSize:     2,
			PushTimeout:   time.Second,
		},
		repo,
		push,
		metrics,
		nil,
		func(_ time.Duration) positions.Ticker { return ticker },
	)

	w.Start()
	defer func() {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		w.Stop(ctx)
	}()

	// Блокируем воркер
	repo.setTrips([]model.StaleTrip{{TripID: blockerTripID, DriverID: "d0"}})
	ticker.Tick()
	metrics.waitStale(t, 1)
	<-enteredBlocker

	// Пытаемся поставить 4 задачи в очередь ёмкостью 2: 2 войдут, 2 будут dropped
	repo.setTrips([]model.StaleTrip{
		{TripID: "t1", DriverID: "d1"},
		{TripID: "t2", DriverID: "d2"},
		{TripID: "t3", DriverID: "d3"},
		{TripID: "t4", DriverID: "d4"},
	})
	ticker.Tick()
	metrics.waitStale(t, 4)

	metrics.mu.Lock()
	assert.Equal(t, 3, metrics.staleChecks["queued"])
	assert.Equal(t, 2, metrics.staleChecks["dropped"])
	metrics.mu.Unlock()

	close(releaseBlocker)
	metrics.waitReq(t, 3)
}

func TestWorker_ParallelPoolProcessing(t *testing.T) {
	t.Parallel()

	const workersCount = 3
	ticker := newFakeTicker()
	metrics := newFakeMetrics()
	repo := &stubRepo{}

	var inFlight atomic.Int64
	allEntered := make(chan struct{})
	releaseAll := make(chan struct{})

	push := &funcPushClient{
		fn: func(_ context.Context, _, _ string) error {
			if inFlight.Add(1) == workersCount {
				close(allEntered)
			}
			<-releaseAll
			return nil
		},
	}

	w := positions.NewWithTicker(
		positions.Config{
			CheckInterval: time.Minute,
			StaleAfter:    time.Minute,
			Workers:       workersCount,
			QueueSize:     10,
			PushTimeout:   time.Second,
		},
		repo,
		push,
		metrics,
		nil,
		func(_ time.Duration) positions.Ticker { return ticker },
	)

	w.Start()
	defer func() {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		w.Stop(ctx)
	}()

	repo.setTrips([]model.StaleTrip{
		{TripID: "t1", DriverID: "d1"},
		{TripID: "t2", DriverID: "d2"},
		{TripID: "t3", DriverID: "d3"},
	})
	ticker.Tick()

	select {
	case <-allEntered:
	case <-time.After(3 * time.Second):
		t.Fatalf("expected %d concurrent workers, got %d", workersCount, inFlight.Load())
	}

	assert.Equal(t, int64(workersCount), w.ActiveWorkers())

	close(releaseAll)
	metrics.waitReq(t, workersCount)
}

func TestWorker_PushErrorDoesNotCrashWorker(t *testing.T) {
	t.Parallel()

	ticker := newFakeTicker()
	metrics := newFakeMetrics()
	repo := &stubRepo{
		trips: []model.StaleTrip{
			{TripID: "fail-trip", DriverID: "d1"},
			{TripID: "ok-trip", DriverID: "d2"},
		},
	}

	push := &funcPushClient{
		fn: func(_ context.Context, _, tripID string) error {
			if tripID == "fail-trip" {
				return errors.New("push unavailable")
			}
			return nil
		},
	}

	w := positions.NewWithTicker(
		positions.Config{
			CheckInterval: time.Minute,
			StaleAfter:    time.Minute,
			Workers:       1,
			QueueSize:     10,
			PushTimeout:   time.Second,
		},
		repo,
		push,
		metrics,
		nil,
		func(_ time.Duration) positions.Ticker { return ticker },
	)

	w.Start()
	ticker.Tick()
	metrics.waitReq(t, 2)

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	w.Stop(ctx)

	metrics.mu.Lock()
	assert.Equal(t, 1, metrics.pushRequests["error"])
	assert.Equal(t, 1, metrics.pushRequests["success"])
	metrics.mu.Unlock()
}

func TestWorker_GracefulShutdownDrainsQueue(t *testing.T) {
	t.Parallel()

	ticker := newFakeTicker()
	metrics := newFakeMetrics()
	repo := &stubRepo{}

	enteredFirst := make(chan struct{})
	releaseFirst := make(chan struct{})

	var processed atomic.Int64
	push := &funcPushClient{
		fn: func(_ context.Context, _, tripID string) error {
			if tripID == "t1" {
				close(enteredFirst)
				<-releaseFirst
			}
			processed.Add(1)
			return nil
		},
	}

	w := positions.NewWithTicker(
		positions.Config{
			CheckInterval: time.Minute,
			StaleAfter:    time.Minute,
			Workers:       1,
			QueueSize:     10,
			PushTimeout:   time.Second,
		},
		repo,
		push,
		metrics,
		nil,
		func(_ time.Duration) positions.Ticker { return ticker },
	)

	w.Start()

	repo.setTrips([]model.StaleTrip{
		{TripID: "t1", DriverID: "d1"},
		{TripID: "t2", DriverID: "d2"},
		{TripID: "t3", DriverID: "d3"},
	})
	ticker.Tick()
	metrics.waitStale(t, 3)
	<-enteredFirst

	stopDone := make(chan struct{})
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		w.Stop(ctx)
		close(stopDone)
	}()

	close(releaseFirst)

	select {
	case <-stopDone:
	case <-time.After(3 * time.Second):
		t.Fatal("Stop timed out")
	}

	assert.Equal(t, int64(3), processed.Load())
	assert.Equal(t, int64(0), w.ActiveWorkers())
	assert.Equal(t, int64(0), w.QueueSize())
	require.Equal(t, 0, len(metrics.reqCh)-3)
}

func TestWorker_PanicDoesNotCrashWorker(t *testing.T) {
	t.Parallel()

	const (
		panicTripID = "panic-trip"
		okTripID    = "ok-trip"
	)

	ticker := newFakeTicker()
	metrics := newFakeMetrics()
	repo := &stubRepo{
		trips: []model.StaleTrip{
			{TripID: panicTripID, DriverID: "d1"},
			{TripID: okTripID, DriverID: "d2"},
		},
	}

	var mu sync.Mutex
	var called []string
	var panickedOnce atomic.Bool

	push := &funcPushClient{
		fn: func(_ context.Context, _, tripID string) error {
			mu.Lock()
			called = append(called, tripID)
			mu.Unlock()

			if tripID == panicTripID && panickedOnce.CompareAndSwap(false, true) {
				panic("push client panicked")
			}
			return nil
		},
	}

	var logBuf bytes.Buffer
	var logMu sync.Mutex
	logger := slog.New(slog.NewJSONHandler(&lockedWriter{mu: &logMu, w: &logBuf}, &slog.HandlerOptions{
		Level: slog.LevelError,
	}))

	w := positions.NewWithTicker(
		positions.Config{
			CheckInterval: time.Minute,
			StaleAfter:    time.Minute,
			Workers:       1,
			QueueSize:     10,
			PushTimeout:   time.Second,
		},
		repo,
		push,
		metrics,
		logger,
		func(_ time.Duration) positions.Ticker { return ticker },
	)

	w.Start()
	defer func() {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		w.Stop(ctx)
	}()

	ticker.Tick()
	metrics.waitStale(t, 2)
	metrics.waitReq(t, 2)

	require.Eventually(t, func() bool {
		return w.ActiveWorkers() == 0
	}, time.Second, time.Millisecond)

	metrics.mu.Lock()
	assert.Equal(t, 2, metrics.staleChecks["queued"])
	assert.Equal(t, 1, metrics.pushRequests["error"])
	assert.Equal(t, 1, metrics.pushRequests["success"])
	metrics.mu.Unlock()

	logMu.Lock()
	logOutput := logBuf.String()
	logMu.Unlock()
	assert.Contains(t, logOutput, `"level":"ERROR"`)
	assert.Contains(t, logOutput, "push client panicked")
	assert.Contains(t, logOutput, `"stack"`)

	// Повторная постановка той же поездки после паники: должна уйти в очередь (не duplicate) и дойти до клиента.
	repo.setTrips([]model.StaleTrip{{TripID: panicTripID, DriverID: "d1"}})
	ticker.Tick()
	metrics.waitStale(t, 1)
	metrics.waitReq(t, 1)

	require.Eventually(t, func() bool {
		return w.ActiveWorkers() == 0
	}, time.Second, time.Millisecond)

	metrics.mu.Lock()
	assert.Equal(t, 3, metrics.staleChecks["queued"])
	assert.Equal(t, 0, metrics.staleChecks["duplicate"])
	assert.Equal(t, 1, metrics.pushRequests["error"])
	assert.Equal(t, 2, metrics.pushRequests["success"])
	metrics.mu.Unlock()

	mu.Lock()
	assert.Equal(t, []string{panicTripID, okTripID, panicTripID}, called)
	mu.Unlock()
}

type lockedWriter struct {
	mu *sync.Mutex
	w  *bytes.Buffer
}

func (l *lockedWriter) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.w.Write(p)
}
