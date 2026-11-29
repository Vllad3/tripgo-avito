package save_test

import (
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"go.uber.org/mock/gomock"

	"github.com/Vllad3/tripgo-avito/internal/domain/trip"
	api "github.com/Vllad3/tripgo-avito/internal/generated"
	"github.com/Vllad3/tripgo-avito/internal/http/domainerror"
	"github.com/Vllad3/tripgo-avito/internal/http/trip/position/save"
	saveuc "github.com/Vllad3/tripgo-avito/internal/usecase/trip/position/save"
)

var tripID = uuid.MustParse("1f0a9c62-4a1c-4f2e-9d33-2a4bb0f0b111")

const validBody = `{
	"coordinates": {"latitude": 59.9350, "longitude": 30.3350},
	"recorded_at": "2026-11-30T12:00:05Z"
}`

func newHandler(t *testing.T) (*save.Handler, *MockuseCase) {
	t.Helper()
	uc := NewMockuseCase(gomock.NewController(t))
	errs := domainerror.NewWriter(slog.New(slog.NewTextHandler(io.Discard, nil)))
	return save.New(uc, errs), uc
}

func call(h *save.Handler, body string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodPost, "/api/v1/trips/"+tripID.String()+"/positions", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	h.Handle(rec, req, tripID)
	return rec
}

func TestHandler_Success(t *testing.T) {
	h, uc := newHandler(t)
	recordedAt := time.Date(2026, 11, 30, 12, 0, 5, 0, time.UTC)

	uc.EXPECT().Execute(gomock.Any(), saveuc.Input{
		TripID:     tripID,
		Point:      trip.Point{Latitude: 59.9350, Longitude: 30.3350},
		RecordedAt: recordedAt,
	}).Return(&trip.Position{
		ID:         42,
		TripID:     tripID,
		Point:      trip.Point{Latitude: 59.9350, Longitude: 30.3350},
		RecordedAt: recordedAt,
	}, nil)

	rec := call(h, validBody)

	if rec.Code != http.StatusCreated {
		t.Fatalf("status = %d, want 201; body: %s", rec.Code, rec.Body.String())
	}
	var got api.TripPosition
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatalf("decode position: %v", err)
	}
	if got.Id != 42 || got.TripId != tripID {
		t.Errorf("position = %+v", got)
	}
	if !got.RecordedAt.Equal(recordedAt) {
		t.Errorf("recorded_at = %v, want %v", got.RecordedAt, recordedAt)
	}
}

func TestHandler_Errors(t *testing.T) {
	tests := []struct {
		name       string
		err        error
		wantStatus int
		wantCode   string
	}{
		{"invalid", &trip.ValidationError{Field: "coordinates.latitude", Message: "must be in [-90, 90]"}, http.StatusBadRequest, "invalid_request"},
		{"not found", trip.ErrTripNotFound, http.StatusNotFound, "trip_not_found"},
		{"completed", trip.ErrTripCompleted, http.StatusConflict, "trip_completed"},
		{"internal", errors.New("pq: password authentication failed"), http.StatusInternalServerError, "internal_error"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			h, uc := newHandler(t)
			uc.EXPECT().Execute(gomock.Any(), gomock.Any()).Return(nil, tt.err)

			rec := call(h, validBody)

			if rec.Code != tt.wantStatus {
				t.Errorf("status = %d, want %d", rec.Code, tt.wantStatus)
			}
			var p api.Problem
			if err := json.Unmarshal(rec.Body.Bytes(), &p); err != nil {
				t.Fatalf("decode problem: %v", err)
			}
			if p.Code != tt.wantCode {
				t.Errorf("code = %q, want %q", p.Code, tt.wantCode)
			}
			if strings.Contains(rec.Body.String(), "password") {
				t.Errorf("body leaks internal error: %s", rec.Body.String())
			}
		})
	}
}

func TestHandler_InvalidBody(t *testing.T) {
	tests := []struct {
		name string
		body string
	}{
		{name: "malformed json", body: `{`},
		{name: "unknown field", body: `{"coordinates":{"latitude":59.9,"longitude":30.3},"recorded_at":"2026-11-30T12:00:05Z","extra":1}`},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			h, _ := newHandler(t)

			rec := call(h, tt.body)

			if rec.Code != http.StatusBadRequest {
				t.Fatalf("status = %d, want 400; body: %s", rec.Code, rec.Body.String())
			}
			var p api.Problem
			if err := json.Unmarshal(rec.Body.Bytes(), &p); err != nil {
				t.Fatalf("decode problem: %v", err)
			}
			if p.Code != "invalid_request" {
				t.Errorf("code = %q, want invalid_request", p.Code)
			}
		})
	}
}
