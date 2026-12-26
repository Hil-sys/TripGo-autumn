package telemetry

import (
	"context"
	"fmt"
	"strings"
	"time"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/exporters/otlp/otlpmetric/otlpmetrichttp"
	metricApi "go.opentelemetry.io/otel/metric"
	"go.opentelemetry.io/otel/sdk/metric"
)

type Metrics struct {
	meter              metricApi.Meter
	HTTPDuration       metricApi.Float64Histogram
	HTTPActiveRequests metricApi.Int64UpDownCounter
	TripsCreated       metricApi.Int64Counter
	TripsCompleted     metricApi.Int64Counter
	PositionsSaved     metricApi.Int64Counter
	StaleChecks        metricApi.Int64Counter
	PositionRequests   metricApi.Int64Counter
	PositionRequestDur metricApi.Float64Histogram
	RPCServerDuration  metricApi.Float64Histogram
	RPCClientDuration  metricApi.Float64Histogram
	MessagingPubDur    metricApi.Float64Histogram
	EventsPublished    metricApi.Int64Counter
	CommandsConsumed   metricApi.Int64Counter
}

func InitMeter(ctx context.Context, endpoint, serviceName, serviceVersion, deploymentEnv string) (*Metrics, func(context.Context) error, error) {
	if endpoint == "" {
		return &Metrics{}, func(context.Context) error { return nil }, nil
	}

	hostPort := strings.TrimPrefix(endpoint, "http://")
	hostPort = strings.TrimPrefix(hostPort, "https://")
	hostPort = strings.TrimRight(hostPort, "/")

	exporter, err := otlpmetrichttp.New(
		ctx,
		otlpmetrichttp.WithEndpoint(hostPort),
		otlpmetrichttp.WithInsecure(),
	)
	if err != nil {
		return nil, nil, fmt.Errorf("create otlp metric exporter: %w", err)
	}

	res, err := newResource(ctx, serviceName, serviceVersion, deploymentEnv)
	if err != nil {
		return nil, nil, fmt.Errorf("create metric resource: %w", err)
	}

	reader := metric.NewPeriodicReader(
		exporter,
		metric.WithInterval(3*time.Second),
	)

	mp := metric.NewMeterProvider(
		metric.WithReader(reader),
		metric.WithResource(res),
	)
	otel.SetMeterProvider(mp)

	meter := mp.Meter(serviceName)

	httpDuration, err := meter.Float64Histogram(
		"http.server.request.duration",
		metricApi.WithDescription("Measures the duration of inbound HTTP requests"),
		metricApi.WithUnit("s"),
	)
	if err != nil {
		return nil, nil, fmt.Errorf("create http.server.request.duration: %w", err)
	}

	httpActiveRequests, err := meter.Int64UpDownCounter(
		"http.server.active_requests",
		metricApi.WithDescription("Number of active HTTP server requests"),
		metricApi.WithUnit("{request}"),
	)
	if err != nil {
		return nil, nil, fmt.Errorf("create http.server.active_requests: %w", err)
	}

	tripsCreated, err := meter.Int64Counter(
		"tripgo.trips.created",
		metricApi.WithDescription("Total number of trips created"),
		metricApi.WithUnit("{trip}"),
	)
	if err != nil {
		return nil, nil, fmt.Errorf("create tripgo.trips.created: %w", err)
	}

	tripsCompleted, err := meter.Int64Counter(
		"tripgo.trips.completed",
		metricApi.WithDescription("Total number of trips completed"),
		metricApi.WithUnit("{trip}"),
	)
	if err != nil {
		return nil, nil, fmt.Errorf("create tripgo.trips.completed: %w", err)
	}

	positionsSaved, err := meter.Int64Counter(
		"tripgo.positions.saved",
		metricApi.WithDescription("Total number of saved trip positions"),
		metricApi.WithUnit("{position}"),
	)
	if err != nil {
		return nil, nil, fmt.Errorf("create tripgo.positions.saved: %w", err)
	}

	staleChecks, err := meter.Int64Counter(
		"tripgo.stale_checks",
		metricApi.WithDescription("Results of stale trip checks"),
		metricApi.WithUnit("{check}"),
	)
	if err != nil {
		return nil, nil, fmt.Errorf("create tripgo.stale_checks: %w", err)
	}

	positionRequests, err := meter.Int64Counter(
		"tripgo.position_requests",
		metricApi.WithDescription("Results of position push requests"),
		metricApi.WithUnit("{request}"),
	)
	if err != nil {
		return nil, nil, fmt.Errorf("create tripgo.position_requests: %w", err)
	}

	positionRequestDur, err := meter.Float64Histogram(
		"tripgo.position_requests.duration",
		metricApi.WithDescription("Duration of Push Service calls for position requests"),
		metricApi.WithUnit("s"),
	)
	if err != nil {
		return nil, nil, fmt.Errorf("create tripgo.position_requests.duration: %w", err)
	}

	rpcServerDuration, err := meter.Float64Histogram(
		"rpc.server.duration",
		metricApi.WithDescription("Duration of inbound gRPC calls"),
		metricApi.WithUnit("s"),
	)
	if err != nil {
		return nil, nil, fmt.Errorf("create rpc.server.duration: %w", err)
	}

	rpcClientDuration, err := meter.Float64Histogram(
		"rpc.client.duration",
		metricApi.WithDescription("Duration of outbound gRPC calls"),
		metricApi.WithUnit("s"),
	)
	if err != nil {
		return nil, nil, fmt.Errorf("create rpc.client.duration: %w", err)
	}

	messagingPubDur, err := meter.Float64Histogram(
		"messaging.publish.duration",
		metricApi.WithDescription("Duration of Kafka publish operations"),
		metricApi.WithUnit("s"),
	)
	if err != nil {
		return nil, nil, fmt.Errorf("create messaging.publish.duration: %w", err)
	}

	eventsPublished, err := meter.Int64Counter(
		"tripgo.events.published",
		metricApi.WithDescription("Total number of published events"),
		metricApi.WithUnit("{event}"),
	)
	if err != nil {
		return nil, nil, fmt.Errorf("create tripgo.events.published: %w", err)
	}

	commandsConsumed, err := meter.Int64Counter(
		"tripgo.commands.consumed",
		metricApi.WithDescription("Results of consumed commands"),
		metricApi.WithUnit("{command}"),
	)
	if err != nil {
		return nil, nil, fmt.Errorf("create tripgo.commands.consumed: %w", err)
	}

	metrics := &Metrics{
		meter:              meter,
		HTTPDuration:       httpDuration,
		HTTPActiveRequests: httpActiveRequests,
		TripsCreated:       tripsCreated,
		TripsCompleted:     tripsCompleted,
		PositionsSaved:     positionsSaved,
		StaleChecks:        staleChecks,
		PositionRequests:   positionRequests,
		PositionRequestDur: positionRequestDur,
		RPCServerDuration:  rpcServerDuration,
		RPCClientDuration:  rpcClientDuration,
		MessagingPubDur:    messagingPubDur,
		EventsPublished:    eventsPublished,
		CommandsConsumed:   commandsConsumed,
	}

	return metrics, mp.Shutdown, nil
}

func (m *Metrics) RegisterActiveTrips(countFn func(ctx context.Context) (int64, error)) error {
	if m == nil || m.meter == nil || countFn == nil {
		return nil
	}

	_, err := m.meter.Int64ObservableGauge(
		"tripgo.trips.active",
		metricApi.WithDescription("Number of currently active trips"),
		metricApi.WithUnit("{trip}"),
		metricApi.WithInt64Callback(func(ctx context.Context, observer metricApi.Int64Observer) error {
			count, err := countFn(ctx)
			if err != nil {
				return err
			}
			observer.Observe(count)
			return nil
		}),
	)
	return err
}

func (m *Metrics) RegisterPositionGauges(queueSizeFn, activeWorkersFn func() int64) error {
	if m == nil || m.meter == nil {
		return nil
	}

	if queueSizeFn != nil {
		if _, err := m.meter.Int64ObservableGauge(
			"tripgo.position_requests.queue.size",
			metricApi.WithDescription("Current number of tasks in the position request queue"),
			metricApi.WithUnit("{task}"),
			metricApi.WithInt64Callback(func(_ context.Context, observer metricApi.Int64Observer) error {
				observer.Observe(queueSizeFn())
				return nil
			}),
		); err != nil {
			return fmt.Errorf("create tripgo.position_requests.queue.size: %w", err)
		}
	}

	if activeWorkersFn != nil {
		if _, err := m.meter.Int64ObservableGauge(
			"tripgo.position_requests.workers.active",
			metricApi.WithDescription("Current number of active position request workers"),
			metricApi.WithUnit("{worker}"),
			metricApi.WithInt64Callback(func(_ context.Context, observer metricApi.Int64Observer) error {
				observer.Observe(activeWorkersFn())
				return nil
			}),
		); err != nil {
			return fmt.Errorf("create tripgo.position_requests.workers.active: %w", err)
		}
	}

	return nil
}

func (m *Metrics) RegisterConsumerLag(lagFn func() int64) error {
	if m == nil || m.meter == nil || lagFn == nil {
		return nil
	}

	_, err := m.meter.Int64ObservableGauge(
		"tripgo.consumer.lag",
		metricApi.WithDescription("Current Kafka consumer lag"),
		metricApi.WithUnit("{message}"),
		metricApi.WithInt64Callback(func(_ context.Context, observer metricApi.Int64Observer) error {
			observer.Observe(lagFn())
			return nil
		}),
	)
	return err
}

func (m *Metrics) TripCreated(ctx context.Context) {
	if m != nil && m.TripsCreated != nil {
		m.TripsCreated.Add(ctx, 1)
	}
}

func (m *Metrics) TripCompleted(ctx context.Context) {
	if m != nil && m.TripsCompleted != nil {
		m.TripsCompleted.Add(ctx, 1)
	}
}

func (m *Metrics) PositionSaved(ctx context.Context) {
	if m != nil && m.PositionsSaved != nil {
		m.PositionsSaved.Add(ctx, 1)
	}
}

func (m *Metrics) StaleCheck(ctx context.Context, result string) {
	if m != nil && m.StaleChecks != nil {
		m.StaleChecks.Add(ctx, 1, metricApi.WithAttributes(
			attribute.String("result", result),
		))
	}
}

func (m *Metrics) PositionRequest(ctx context.Context, result string) {
	if m != nil && m.PositionRequests != nil {
		m.PositionRequests.Add(ctx, 1, metricApi.WithAttributes(
			attribute.String("result", result),
		))
	}
}

func (m *Metrics) PositionRequestDuration(ctx context.Context, result string, durationSeconds float64) {
	if m != nil && m.PositionRequestDur != nil {
		m.PositionRequestDur.Record(ctx, durationSeconds, metricApi.WithAttributes(
			attribute.String("result", result),
		))
	}
}

func (m *Metrics) RecordHTTPRequest(ctx context.Context, duration float64, method, route string, statusCode int) {
	if m != nil && m.HTTPDuration != nil {
		m.HTTPDuration.Record(ctx, duration, metricApi.WithAttributes(
			attribute.String("http.request.method", method),
			attribute.String("http.route", route),
			attribute.Int("http.response.status_code", statusCode),
		))
	}
}

func (m *Metrics) IncActiveRequests(ctx context.Context, method, route string) {
	if m != nil && m.HTTPActiveRequests != nil {
		m.HTTPActiveRequests.Add(ctx, 1, metricApi.WithAttributes(
			attribute.String("http.request.method", method),
			attribute.String("http.route", route),
		))
	}
}

func (m *Metrics) DecActiveRequests(ctx context.Context, method, route string) {
	if m != nil && m.HTTPActiveRequests != nil {
		m.HTTPActiveRequests.Add(ctx, -1, metricApi.WithAttributes(
			attribute.String("http.request.method", method),
			attribute.String("http.route", route),
		))
	}
}

func (m *Metrics) RecordRPCServer(ctx context.Context, method, statusCode string, durationSeconds float64) {
	if m != nil && m.RPCServerDuration != nil {
		m.RPCServerDuration.Record(ctx, durationSeconds, metricApi.WithAttributes(
			attribute.String("rpc.method", method),
			attribute.String("rpc.grpc.status_code", statusCode),
		))
	}
}

func (m *Metrics) RecordRPCClient(ctx context.Context, method, statusCode string, durationSeconds float64) {
	if m != nil && m.RPCClientDuration != nil {
		m.RPCClientDuration.Record(ctx, durationSeconds, metricApi.WithAttributes(
			attribute.String("rpc.method", method),
			attribute.String("rpc.grpc.status_code", statusCode),
		))
	}
}

func (m *Metrics) RecordMessagingPublish(ctx context.Context, destination string, durationSeconds float64) {
	if m != nil && m.MessagingPubDur != nil {
		m.MessagingPubDur.Record(ctx, durationSeconds, metricApi.WithAttributes(
			attribute.String("messaging.destination.name", destination),
		))
	}
}

func (m *Metrics) EventPublished(ctx context.Context, eventType, result string) {
	if m != nil && m.EventsPublished != nil {
		m.EventsPublished.Add(ctx, 1, metricApi.WithAttributes(
			attribute.String("event_type", eventType),
			attribute.String("result", result),
		))
	}
}

func (m *Metrics) CommandConsumed(ctx context.Context, result string) {
	if m != nil && m.CommandsConsumed != nil {
		m.CommandsConsumed.Add(ctx, 1, metricApi.WithAttributes(
			attribute.String("result", result),
		))
	}
}
