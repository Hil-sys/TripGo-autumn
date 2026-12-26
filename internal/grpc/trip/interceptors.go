package trip

import (
	"context"
	"log/slog"
	"runtime/debug"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

func UnaryServerInterceptor(logger *slog.Logger, metrics metricsRecorder) grpc.UnaryServerInterceptor {
	return func(ctx context.Context, req any, info *grpc.UnaryServerInfo, handler grpc.UnaryHandler) (resp any, err error) {
		start := time.Now()
		panicked := true

		defer func() {
			if rec := recover(); rec != nil {
				err = status.Error(codes.Internal, "internal server error")
				if logger != nil {
					logger.ErrorContext(ctx, "grpc request panicked",
						slog.String("method", info.FullMethod),
						slog.Any("panic", rec),
						slog.String("stack", string(debug.Stack())),
					)
				}
			}

			duration := time.Since(start)
			code := status.Code(err)
			if err == nil && !panicked {
				code = codes.OK
			}

			if metrics != nil {
				metrics.RecordRPCServer(ctx, info.FullMethod, code.String(), duration.Seconds())
			}

			if logger != nil {
				attrs := []any{
					slog.String("method", info.FullMethod),
					slog.String("grpc_code", code.String()),
					slog.Int64("duration_ms", duration.Milliseconds()),
				}
				if code == codes.Internal {
					logger.ErrorContext(ctx, "grpc request handled", attrs...)
				} else {
					logger.InfoContext(ctx, "grpc request handled", attrs...)
				}
			}
		}()

		resp, err = handler(ctx, req)
		panicked = false
		return resp, err
	}
}
