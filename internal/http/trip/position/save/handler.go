package save

import (
	"encoding/json"
	"net/http"

	"github.com/google/uuid"

	"github.com/Vllad3/tripgo-avito/internal/domain/trip"
	api "github.com/Vllad3/tripgo-avito/internal/generated"
	"github.com/Vllad3/tripgo-avito/internal/http/domainerror"
	"github.com/Vllad3/tripgo-avito/internal/http/response"
	"github.com/Vllad3/tripgo-avito/internal/http/trip/dto"
	saveuc "github.com/Vllad3/tripgo-avito/internal/usecase/trip/position/save"
)

type Handler struct {
	uc   useCase
	errs *domainerror.Writer
}

func New(uc useCase, errs *domainerror.Writer) *Handler {
	return &Handler{uc: uc, errs: errs}
}

func (h *Handler) Handle(w http.ResponseWriter, r *http.Request, tripID uuid.UUID) {
	var body api.CreateTripPositionJSONRequestBody

	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	if err := dec.Decode(&body); err != nil {
		h.errs.Error(w, r, &trip.ValidationError{
			Field:   "body",
			Message: "must be a valid JSON object without unknown fields",
		})
		return
	}

	saved, err := h.uc.Execute(r.Context(), saveuc.Input{
		TripID: tripID,
		Point: trip.Point{
			Latitude:  body.Coordinates.Latitude,
			Longitude: body.Coordinates.Longitude,
		},
		RecordedAt: body.RecordedAt,
	})
	if err != nil {
		h.errs.Error(w, r, err)
		return
	}

	if err := response.JSON(w, http.StatusCreated, dto.ToAPIPosition(*saved)); err != nil {
		h.errs.LogError(r, err)
	}
}
