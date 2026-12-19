package push_test

import (
	"context"
	"net"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/Hil-sys/TripGo-autumn/internal/gateway/push"
	pushv1 "github.com/Hil-sys/TripGo-autumn/internal/generated/push/v1"
)

type stubPushServer struct {
	pushv1.UnimplementedPushServiceServer
	fn func(ctx context.Context, req *pushv1.SendPushRequest) (*pushv1.SendPushResponse, error)
}

func (s *stubPushServer) SendPush(ctx context.Context, req *pushv1.SendPushRequest) (*pushv1.SendPushResponse, error) {
	return s.fn(ctx, req)
}

func startTestPushGRPCServer(t *testing.T, fn func(context.Context, *pushv1.SendPushRequest) (*pushv1.SendPushResponse, error)) string {
	t.Helper()

	lis, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)

	srv := grpc.NewServer()
	pushv1.RegisterPushServiceServer(srv, &stubPushServer{fn: fn})

	go func() {
		_ = srv.Serve(lis)
	}()

	t.Cleanup(func() {
		srv.Stop()
	})

	return lis.Addr().String()
}

func TestGRPCClient_RequestPosition(t *testing.T) {
	t.Parallel()

	driverID := uuid.NewString()
	tripID := uuid.NewString()

	addr := startTestPushGRPCServer(t, func(_ context.Context, req *pushv1.SendPushRequest) (*pushv1.SendPushResponse, error) {
		assert.NotEmpty(t, req.GetRequestId())
		assert.Equal(t, driverID, req.GetRecipientId())
		assert.Equal(t, pushv1.PushKind_PUSH_KIND_REQUEST_POSITION, req.GetKind())
		assert.Equal(t, tripID, req.GetData()["trip_id"])
		return &pushv1.SendPushResponse{
			MessageId:  "msg-1",
			AcceptedAt: timestamppb.Now(),
		}, nil
	})

	client, err := push.NewGRPCClient(addr, nil, nil)
	require.NoError(t, err)
	defer client.Close()

	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()

	assert.NoError(t, client.RequestPosition(ctx, driverID, tripID))
}

func TestGRPCClient_RequestPosition_Errors(t *testing.T) {
	t.Parallel()

	for _, code := range []codes.Code{codes.Unavailable, codes.DeadlineExceeded, codes.ResourceExhausted} {
		code := code
		t.Run(code.String(), func(t *testing.T) {
			t.Parallel()

			addr := startTestPushGRPCServer(t, func(_ context.Context, _ *pushv1.SendPushRequest) (*pushv1.SendPushResponse, error) {
				return nil, status.Error(code, "simulated error")
			})

			client, err := push.NewGRPCClient(addr, nil, nil)
			require.NoError(t, err)
			defer client.Close()

			err = client.RequestPosition(context.Background(), uuid.NewString(), uuid.NewString())
			require.Error(t, err)
			assert.Contains(t, err.Error(), code.String())
		})
	}
}
