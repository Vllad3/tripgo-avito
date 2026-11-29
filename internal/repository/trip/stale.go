package trip

import (
	"context"
	"fmt"
	"time"

	domain "github.com/Vllad3/tripgo-avito/internal/domain/trip"
)

// StaleTrips возвращает активные поездки, по которым координат не было дольше
// staleAfter. Порог и момент сравнения считаются в базе: в Go передаём только
// длительность, чтобы все сканеры использовали одно и то же "сейчас".
func (r *Repository) StaleTrips(ctx context.Context, staleAfter time.Duration) ([]domain.StaleTrip, error) {
	ctx, cancel := context.WithTimeout(ctx, r.queryTimeout)
	defer cancel()

	const query = `
		SELECT id, driver_id, COALESCE(last_position_at, started_at) AS last_seen_at
		FROM trips
		WHERE status = 'active'
		  AND COALESCE(last_position_at, started_at) < now() - make_interval(secs => $1)
		ORDER BY COALESCE(last_position_at, started_at), id`

	rows, err := r.db(ctx).Query(ctx, query, staleAfter.Seconds())
	if err != nil {
		return nil, fmt.Errorf("select stale trips: %w", err)
	}
	defer rows.Close()

	trips := make([]domain.StaleTrip, 0)
	for rows.Next() {
		var t domain.StaleTrip
		if err := rows.Scan(&t.ID, &t.DriverID, &t.LastSeenAt); err != nil {
			return nil, fmt.Errorf("scan stale trip: %w", err)
		}
		t.LastSeenAt = t.LastSeenAt.UTC()
		trips = append(trips, t)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate stale trips: %w", err)
	}

	return trips, nil
}
