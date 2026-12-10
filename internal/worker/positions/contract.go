//go:generate mockgen -source ${GOFILE} -destination mocks_test.go -package ${GOPACKAGE}_test
package positions

import (
	"context"
	"time"

	"github.com/Hil-sys/TripGo-autumn/internal/model"
)

type (
	staleTripRepository interface {
		ListStaleTrips(ctx context.Context, staleAfter time.Duration) ([]model.StaleTrip, error)
	}

	pushClient interface {
		RequestPosition(ctx context.Context, driverID, tripID string) error
	}

	metricsRecorder interface {
		StaleCheck(ctx context.Context, result string)
		PositionRequest(ctx context.Context, result string)
		PositionRequestDuration(ctx context.Context, result string, durationSeconds float64)
	}

	Ticker interface {
		C() <-chan time.Time
		Stop()
	}
)
