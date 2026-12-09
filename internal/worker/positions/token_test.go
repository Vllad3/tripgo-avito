package positions

import (
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/Vllad3/tripgo-avito/internal/domain/trip"
)

func TestClaimAndFinishUseEnqueueToken(t *testing.T) {
	w, err := New(nil, nil, Config{
		CheckInterval:  time.Minute,
		StaleAfter:     time.Minute,
		Workers:        1,
		QueueSize:      4,
		RequestTimeout: time.Second,
	}, Options{})
	if err != nil {
		t.Fatalf("new worker: %v", err)
	}

	id := uuid.New()
	w.pending[id] = 2

	stale := task{trip: trip.StaleTrip{ID: id}, token: 1}
	if w.claim(stale, time.Now()) {
		t.Fatal("stale task claimed a fresh pending key")
	}
	w.finish(stale)
	if got := w.pending[id]; got != 2 {
		t.Fatalf("pending token = %d, want 2", got)
	}

	fresh := task{trip: trip.StaleTrip{ID: id}, token: 2}
	if !w.claim(fresh, time.Now()) {
		t.Fatal("fresh task was not claimed")
	}
	w.finish(fresh)
	if _, ok := w.pending[id]; ok {
		t.Fatal("pending key was not removed after finish")
	}
}
