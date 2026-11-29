//go:build integration

package trip_test

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
)

func TestRepository_StaleTrips(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	now := time.Now().UTC().Truncate(time.Microsecond)

	// Давно начатая поездка без единой координаты — должна попасть в выборку.
	oldNoPositions := e.newTrip(t, uuid.New())
	oldNoPositions.StartedAt = now.Add(-3 * time.Hour)
	if err := e.repo.Save(ctx, oldNoPositions); err != nil {
		t.Fatalf("save old trip: %v", err)
	}

	// Ещё старше, но с недавней координатой — не должна попасть.
	fresh := e.newTrip(t, uuid.New())
	fresh.StartedAt = now.Add(-5 * time.Hour)
	if err := e.repo.Save(ctx, fresh); err != nil {
		t.Fatalf("save fresh trip: %v", err)
	}
	e.savePosition(t, fresh.ID, fresh.Start, now.Add(-10*time.Second))

	// Недавно начатая поездка без координат — не должна попасть.
	recent := e.newTrip(t, uuid.New())
	recent.StartedAt = now.Add(-10 * time.Second)
	if err := e.repo.Save(ctx, recent); err != nil {
		t.Fatalf("save recent trip: %v", err)
	}

	// Давняя, но завершённая — не должна попасть.
	completed := e.newTrip(t, uuid.New())
	completed.StartedAt = now.Add(-4 * time.Hour)
	if err := e.repo.Save(ctx, completed); err != nil {
		t.Fatalf("save completed trip: %v", err)
	}
	if err := completed.Finish(now.Add(-3 * time.Hour)); err != nil {
		t.Fatalf("finish trip: %v", err)
	}
	if err := e.repo.Update(ctx, completed); err != nil {
		t.Fatalf("update completed trip: %v", err)
	}

	got, err := e.repo.StaleTrips(ctx, time.Minute)
	if err != nil {
		t.Fatalf("stale trips: %v", err)
	}

	selected := make(map[uuid.UUID]struct{}, len(got))
	for _, s := range got {
		selected[s.ID] = struct{}{}
	}
	if _, ok := selected[oldNoPositions.ID]; !ok {
		t.Error("stale trip without positions was not selected")
	}
	for name, id := range map[string]uuid.UUID{
		"fresh":     fresh.ID,
		"recent":    recent.ID,
		"completed": completed.ID,
	} {
		if _, ok := selected[id]; ok {
			t.Errorf("%s trip was selected", name)
		}
	}

	for _, s := range got {
		if s.ID != oldNoPositions.ID {
			continue
		}
		if s.DriverID != oldNoPositions.DriverID {
			t.Errorf("driver id = %s, want %s", s.DriverID, oldNoPositions.DriverID)
		}
		if !s.LastSeenAt.Equal(oldNoPositions.StartedAt) {
			t.Errorf("last seen = %v, want %v", s.LastSeenAt, oldNoPositions.StartedAt)
		}
	}
}

func TestRepository_StaleTrips_OrderedByOldestFirst(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	now := time.Now().UTC().Truncate(time.Microsecond)

	oldest := e.newTrip(t, uuid.New())
	oldest.StartedAt = now.Add(-5 * time.Hour)
	if err := e.repo.Save(ctx, oldest); err != nil {
		t.Fatalf("save oldest: %v", err)
	}

	second := e.newTrip(t, uuid.New())
	second.StartedAt = now.Add(-2 * time.Hour)
	if err := e.repo.Save(ctx, second); err != nil {
		t.Fatalf("save second: %v", err)
	}

	got, err := e.repo.StaleTrips(ctx, time.Minute)
	if err != nil {
		t.Fatalf("stale trips: %v", err)
	}

	var ours []uuid.UUID
	for _, s := range got {
		if s.ID == oldest.ID || s.ID == second.ID {
			ours = append(ours, s.ID)
		}
	}
	if len(ours) != 2 {
		t.Fatalf("selected our trips = %d, want 2", len(ours))
	}
	if ours[0] != oldest.ID || ours[1] != second.ID {
		t.Errorf("order = %s/%s, want %s/%s", ours[0], ours[1], oldest.ID, second.ID)
	}
}
