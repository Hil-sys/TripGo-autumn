//go:generate mockgen -source ${GOFILE} -destination mocks_test.go -package ${GOPACKAGE}_test
package addposition

import (
	"context"

	"github.com/Hil-sys/TripGo-autumn/internal/model"
	usecase "github.com/Hil-sys/TripGo-autumn/internal/usecase/trip/addposition"
)

type (
	usecaseInterface interface {
		Execute(ctx context.Context, input usecase.Input) (model.TripPosition, error)
	}

	metricsRecorder interface {
		PositionSaved(ctx context.Context)
	}
)
