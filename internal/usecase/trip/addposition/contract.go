//go:generate mockgen -source ${GOFILE} -destination mocks_test.go -package ${GOPACKAGE}_test
package addposition

import (
	"context"
	"time"

	"github.com/Hil-sys/TripGo-autumn/internal/model"
)

type (
	tripRepository interface {
		GetByIDForUpdate(ctx context.Context, id string) (model.Trip, error)
		SavePosition(ctx context.Context, pos *model.TripPosition) error
		UpdateLastPositionAt(ctx context.Context, tripID string, recordedAt time.Time) error
	}

	txManager interface {
		Do(ctx context.Context, fn func(ctx context.Context) error) error
	}

	positionQueueCanceller interface {
		Cancel(tripID string)
	}
)
