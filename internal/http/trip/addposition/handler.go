package addposition

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"time"

	domain "github.com/Hil-sys/TripGo-autumn/internal/domain/trip"
	"github.com/Hil-sys/TripGo-autumn/internal/generated"
	"github.com/Hil-sys/TripGo-autumn/internal/http/domainerror"
	"github.com/Hil-sys/TripGo-autumn/internal/http/trip"
	"github.com/Hil-sys/TripGo-autumn/internal/model"
	usecase "github.com/Hil-sys/TripGo-autumn/internal/usecase/trip/addposition"
)

const errNullOrMissing = "cannot be null or missing"

type rawCoordinates struct {
	Latitude  *float64 `json:"latitude"`
	Longitude *float64 `json:"longitude"`
}

type rawCreatePositionRequest struct {
	Coordinates *rawCoordinates `json:"coordinates"`
	RecordedAt  *time.Time      `json:"recorded_at"`
}

func (req *rawCreatePositionRequest) validate() error {
	if req.Coordinates == nil {
		return domain.ValidationError{Field: "coordinates", Reason: errNullOrMissing}
	}
	if req.Coordinates.Latitude == nil {
		return domain.ValidationError{Field: "coordinates.latitude", Reason: errNullOrMissing}
	}
	if req.Coordinates.Longitude == nil {
		return domain.ValidationError{Field: "coordinates.longitude", Reason: errNullOrMissing}
	}
	if req.RecordedAt == nil || req.RecordedAt.IsZero() {
		return domain.ValidationError{Field: "recorded_at", Reason: errNullOrMissing}
	}
	return nil
}

type Handler struct {
	uc      usecaseInterface
	metrics metricsRecorder
	logger  *slog.Logger
}

func NewHandler(uc usecaseInterface, metrics metricsRecorder, logger *slog.Logger) *Handler {
	return &Handler{
		uc:      uc,
		metrics: metrics,
		logger:  logger,
	}
}

func (h *Handler) Handle(w http.ResponseWriter, r *http.Request, tripID string) {
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()

	var req rawCreatePositionRequest
	if err := dec.Decode(&req); err != nil {
		status, prob := domainerror.Problem(
			domain.ValidationError{Field: "body", Reason: fmt.Sprintf("invalid json payload: %v", err)},
			r.URL.Path,
		)
		writeProblem(w, status, prob)
		return
	}

	var extra json.RawMessage
	if err := dec.Decode(&extra); !errors.Is(err, io.EOF) {
		status, prob := domainerror.Problem(
			domain.ValidationError{Field: "body", Reason: "unexpected data after json object"},
			r.URL.Path,
		)
		writeProblem(w, status, prob)
		return
	}

	if err := req.validate(); err != nil {
		status, prob := domainerror.Problem(err, r.URL.Path)
		writeProblem(w, status, prob)
		return
	}

	created, err := h.uc.Execute(r.Context(), usecase.Input{
		TripID: tripID,
		Coordinates: model.Point{
			Latitude:  *req.Coordinates.Latitude,
			Longitude: *req.Coordinates.Longitude,
		},
		RecordedAt: *req.RecordedAt,
	})
	if err != nil {
		status, prob := domainerror.Problem(err, r.URL.Path)
		if status >= http.StatusInternalServerError && h.logger != nil {
			h.logger.ErrorContext(r.Context(), "failed to save trip position", slog.Any("error", err))
		}
		writeProblem(w, status, prob)
		return
	}

	if h.metrics != nil {
		h.metrics.PositionSaved(r.Context())
	}

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusCreated)
	_ = json.NewEncoder(w).Encode(trip.PositionToAPI(created))
}

func writeProblem(w http.ResponseWriter, status int, prob api.Problem) {
	w.Header().Set("Content-Type", "application/problem+json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(prob)
}
