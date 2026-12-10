package positions

import (
	"context"
	"fmt"
	"log/slog"
	"runtime/debug"
	"sync"
	"sync/atomic"
	"time"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/trace"
)

const (
	resultQueued    = "queued"
	resultDuplicate = "duplicate"
	resultDropped   = "dropped"

	resultSuccess   = "success"
	resultError     = "error"
	resultCancelled = "cancelled"
)

type Config struct {
	CheckInterval time.Duration
	StaleAfter    time.Duration
	Workers       int
	QueueSize     int
	PushTimeout   time.Duration
}

type task struct {
	tripID   string
	driverID string
	token    uint64
	scanSpan trace.SpanContext
}

type pendingEntry struct {
	token    uint64
	inFlight bool
}

type realTicker struct {
	t *time.Ticker
}

func (r *realTicker) C() <-chan time.Time { return r.t.C }
func (r *realTicker) Stop()               { r.t.Stop() }

type Worker struct {
	cfg           Config
	repo          staleTripRepository
	pushClient    pushClient
	metrics       metricsRecorder
	logger        *slog.Logger
	tracer        trace.Tracer
	tickerFactory func(time.Duration) Ticker

	queue         chan task
	mu            sync.Mutex
	pending       map[string]pendingEntry
	nextToken     uint64
	activeWorkers atomic.Int64

	scanCancel    context.CancelFunc
	workersCancel context.CancelFunc
	scannerDone   chan struct{}
	workersWg     sync.WaitGroup
	stopOnce      sync.Once
}

func New(
	cfg Config,
	repo staleTripRepository,
	push pushClient,
	metrics metricsRecorder,
	logger *slog.Logger,
) *Worker {
	return NewWithTicker(cfg, repo, push, metrics, logger, func(d time.Duration) Ticker {
		return &realTicker{t: time.NewTicker(d)}
	})
}

func NewWithTicker(
	cfg Config,
	repo staleTripRepository,
	push pushClient,
	metrics metricsRecorder,
	logger *slog.Logger,
	tickerFactory func(time.Duration) Ticker,
) *Worker {
	return &Worker{
		cfg:           cfg,
		repo:          repo,
		pushClient:    push,
		metrics:       metrics,
		logger:        logger,
		tracer:        otel.Tracer("trip-service/positions-worker"),
		tickerFactory: tickerFactory,
		queue:         make(chan task, cfg.QueueSize),
		pending:       make(map[string]pendingEntry),
	}
}

func (w *Worker) Start() {
	scanCtx, scanCancel := context.WithCancel(context.Background())
	workersCtx, workersCancel := context.WithCancel(context.Background())

	w.scanCancel = scanCancel
	w.workersCancel = workersCancel
	w.scannerDone = make(chan struct{})

	for i := 0; i < w.cfg.Workers; i++ {
		w.workersWg.Add(1)
		go w.runWorker(workersCtx)
	}

	go w.runScanner(scanCtx)
}

func (w *Worker) Stop(shutdownCtx context.Context) {
	w.stopOnce.Do(func() {
		if w.scanCancel != nil {
			w.scanCancel()
		}
		if w.scannerDone != nil {
			<-w.scannerDone
		}

		close(w.queue)

		workersDone := make(chan struct{})
		go func() {
			w.workersWg.Wait()
			close(workersDone)
		}()

		select {
		case <-workersDone:
		case <-shutdownCtx.Done():
			if w.workersCancel != nil {
				w.workersCancel()
			}
			<-workersDone
		}
	})
}

func (w *Worker) Cancel(tripID string) {
	w.mu.Lock()
	if entry, ok := w.pending[tripID]; ok && !entry.inFlight {
		delete(w.pending, tripID)
	}
	w.mu.Unlock()
}

func (w *Worker) QueueSize() int64 {
	return int64(len(w.queue))
}

func (w *Worker) ActiveWorkers() int64 {
	return w.activeWorkers.Load()
}

func (w *Worker) runScanner(ctx context.Context) {
	defer close(w.scannerDone)

	ticker := w.tickerFactory(w.cfg.CheckInterval)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C():
			if ctx.Err() != nil {
				return
			}
			w.scanOnce(ctx)
		}
	}
}

func (w *Worker) scanOnce(ctx context.Context) {
	scanCtx, span := w.tracer.Start(ctx, "positions.scan")
	defer span.End()

	trips, err := w.repo.ListStaleTrips(scanCtx, w.cfg.StaleAfter)
	if err != nil {
		if ctx.Err() != nil {
			return
		}
		span.RecordError(err)
		span.SetStatus(codes.Error, err.Error())
		if w.logger != nil {
			w.logger.ErrorContext(scanCtx, "failed to list stale trips", slog.Any("error", err))
		}
		return
	}

	scanSpanCtx := span.SpanContext()
	for _, st := range trips {
		if ctx.Err() != nil {
			return
		}
		w.enqueue(scanCtx, st.TripID, st.DriverID, scanSpanCtx)
	}
}

func (w *Worker) enqueue(ctx context.Context, tripID, driverID string, scanSpan trace.SpanContext) {
	w.mu.Lock()
	if _, exists := w.pending[tripID]; exists {
		w.mu.Unlock()
		w.recordStaleCheck(ctx, resultDuplicate)
		return
	}

	w.nextToken++
	tok := w.nextToken
	t := task{
		tripID:   tripID,
		driverID: driverID,
		token:    tok,
		scanSpan: scanSpan,
	}

	select {
	case w.queue <- t:
		w.pending[tripID] = pendingEntry{token: tok}
		w.mu.Unlock()
		w.recordStaleCheck(ctx, resultQueued)
	default:
		w.mu.Unlock()
		w.recordStaleCheck(ctx, resultDropped)
		if w.logger != nil {
			w.logger.WarnContext(ctx, "position request queue is full, task dropped", slog.String("trip_id", tripID))
		}
	}
}

func (w *Worker) runWorker(ctx context.Context) {
	defer w.workersWg.Done()

	for t := range w.queue {
		w.processTask(ctx, t)
	}
}

func (w *Worker) processTask(ctx context.Context, t task) {
	w.mu.Lock()
	entry, ok := w.pending[t.tripID]
	if !ok || entry.token != t.token {
		w.mu.Unlock()
		w.recordPositionRequest(ctx, resultCancelled)
		return
	}
	entry.inFlight = true
	w.pending[t.tripID] = entry
	w.mu.Unlock()

	defer func() {
		w.mu.Lock()
		if cur, exists := w.pending[t.tripID]; exists && cur.token == t.token {
			delete(w.pending, t.tripID)
		}
		w.mu.Unlock()
	}()

	w.activeWorkers.Add(1)
	defer w.activeWorkers.Add(-1)

	baseCtx := trace.ContextWithSpanContext(ctx, trace.SpanContext{})
	var opts []trace.SpanStartOption
	if t.scanSpan.IsValid() {
		opts = append(opts, trace.WithLinks(trace.Link{SpanContext: t.scanSpan}))
	}
	taskCtx, span := w.tracer.Start(baseCtx, "positions.request_push", opts...)
	defer span.End()

	reqCtx, cancel := context.WithTimeout(taskCtx, w.cfg.PushTimeout)
	defer cancel()

	start := time.Now()
	defer func() {
		if rec := recover(); rec != nil {
			duration := time.Since(start).Seconds()
			stack := string(debug.Stack())
			span.RecordError(fmt.Errorf("panic: %v", rec))
			span.SetStatus(codes.Error, "panic")
			w.recordPositionRequest(taskCtx, resultError)
			w.recordPositionRequestDuration(taskCtx, resultError, duration)
			if w.logger != nil {
				w.logger.ErrorContext(taskCtx, "panic while processing position task",
					slog.Any("panic", rec),
					slog.String("stack", stack),
					slog.String("trip_id", t.tripID),
					slog.String("driver_id", t.driverID),
				)
			}
		}
	}()

	err := w.pushClient.RequestPosition(reqCtx, t.driverID, t.tripID)
	duration := time.Since(start).Seconds()

	if err != nil {
		span.RecordError(err)
		span.SetStatus(codes.Error, err.Error())
		w.recordPositionRequest(taskCtx, resultError)
		w.recordPositionRequestDuration(taskCtx, resultError, duration)
		if w.logger != nil {
			w.logger.ErrorContext(taskCtx, "failed to request position via push service",
				slog.String("trip_id", t.tripID),
				slog.String("driver_id", t.driverID),
				slog.Any("error", err),
			)
		}
		return
	}

	w.recordPositionRequest(taskCtx, resultSuccess)
	w.recordPositionRequestDuration(taskCtx, resultSuccess, duration)
}

func (w *Worker) recordStaleCheck(ctx context.Context, result string) {
	if w.metrics != nil {
		w.metrics.StaleCheck(ctx, result)
	}
}

func (w *Worker) recordPositionRequest(ctx context.Context, result string) {
	if w.metrics != nil {
		w.metrics.PositionRequest(ctx, result)
	}
}

func (w *Worker) recordPositionRequestDuration(ctx context.Context, result string, durationSeconds float64) {
	if w.metrics != nil {
		w.metrics.PositionRequestDuration(ctx, result, durationSeconds)
	}
}
