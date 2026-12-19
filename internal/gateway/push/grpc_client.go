package push

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	"github.com/google/uuid"
	"go.opentelemetry.io/contrib/instrumentation/google.golang.org/grpc/otelgrpc"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/status"

	pushv1 "github.com/Hil-sys/TripGo-autumn/internal/generated/push/v1"
)

const sendPushMethod = "/tripgo.push.v1.PushService/SendPush"

type RPCClientMetrics interface {
	RecordRPCClient(ctx context.Context, method, statusCode string, durationSeconds float64)
}

type GRPCClient struct {
	conn    *grpc.ClientConn
	client  pushv1.PushServiceClient
	metrics RPCClientMetrics
	logger  *slog.Logger
}

func NewGRPCClient(addr string, metrics RPCClientMetrics, logger *slog.Logger) (*GRPCClient, error) {
	conn, err := grpc.NewClient(
		addr,
		grpc.WithTransportCredentials(insecure.NewCredentials()),
		grpc.WithStatsHandler(otelgrpc.NewClientHandler()),
	)
	if err != nil {
		return nil, fmt.Errorf("create push grpc client: %w", err)
	}

	return &GRPCClient{
		conn:    conn,
		client:  pushv1.NewPushServiceClient(conn),
		metrics: metrics,
		logger:  logger,
	}, nil
}

func (c *GRPCClient) RequestPosition(ctx context.Context, driverID, tripID string) error {
	start := time.Now()

	_, err := c.client.SendPush(ctx, &pushv1.SendPushRequest{
		RequestId:   uuid.NewString(),
		RecipientId: driverID,
		Kind:        pushv1.PushKind_PUSH_KIND_REQUEST_POSITION,
		Data: map[string]string{
			"trip_id": tripID,
		},
	})

	duration := time.Since(start).Seconds()
	code := status.Code(err)
	if err == nil {
		code = codes.OK
	}

	if c.metrics != nil {
		c.metrics.RecordRPCClient(ctx, sendPushMethod, code.String(), duration)
	}

	if err != nil {
		if c.logger != nil {
			switch code {
			case codes.Unavailable:
				c.logger.ErrorContext(ctx, "push grpc service unavailable", slog.String("grpc_code", code.String()), slog.Any("error", err))
			case codes.DeadlineExceeded:
				c.logger.ErrorContext(ctx, "push grpc request deadline exceeded", slog.String("grpc_code", code.String()), slog.Any("error", err))
			case codes.ResourceExhausted:
				c.logger.ErrorContext(ctx, "push grpc rate limit exhausted", slog.String("grpc_code", code.String()), slog.Any("error", err))
			default:
				c.logger.ErrorContext(ctx, "push grpc request failed", slog.String("grpc_code", code.String()), slog.Any("error", err))
			}
		}
		return fmt.Errorf("send push grpc (%s): %w", code.String(), err)
	}

	return nil
}

func (c *GRPCClient) Close() {
	if c.conn != nil {
		_ = c.conn.Close()
	}
}
