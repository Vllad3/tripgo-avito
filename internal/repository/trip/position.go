package trip

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	domain "github.com/Vllad3/tripgo-avito/internal/domain/trip"
)

const positionsTable = "trip_positions"

// TouchLastPosition обновляет время последней координаты поездки.
//
// Сравнение делается в самом UPDATE: координаты приходят пачкой и могут быть
// не по порядку. GREATEST не даёт старой координате состарить поездку.
func (r *Repository) TouchLastPosition(ctx context.Context, tripID uuid.UUID, recordedAt time.Time) error {
	ctx, cancel := context.WithTimeout(ctx, r.queryTimeout)
	defer cancel()

	const query = `
		UPDATE trips
		SET last_position_at = GREATEST(COALESCE(last_position_at, $2), $2),
		    updated_at = NOW()
		WHERE id = $1 AND status = 'active'`

	tag, err := r.db(ctx).Exec(ctx, query, tripID, recordedAt)
	if err != nil {
		return fmt.Errorf("touch last position: %w", err)
	}
	if tag.RowsAffected() > 0 {
		return nil
	}

	var status string
	err = r.db(ctx).QueryRow(ctx, `SELECT status FROM trips WHERE id = $1`, tripID).Scan(&status)
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.ErrTripNotFound
	}
	if err != nil {
		return fmt.Errorf("select trip status: %w", err)
	}
	if domain.Status(status) == domain.StatusCompleted {
		return domain.ErrTripCompleted
	}

	return fmt.Errorf("touch last position: unexpected trip status %q", status)
}

func (r *Repository) InsertPosition(ctx context.Context, p *domain.Position) error {
	ctx, cancel := context.WithTimeout(ctx, r.queryTimeout)
	defer cancel()

	const query = `
		INSERT INTO ` + positionsTable + ` (trip_id, latitude, longitude, recorded_at)
		VALUES ($1, $2, $3, $4)
		RETURNING id`

	err := r.db(ctx).QueryRow(ctx, query, p.TripID, p.Point.Latitude, p.Point.Longitude, p.RecordedAt).Scan(&p.ID)
	if err != nil {
		return fmt.Errorf("insert trip position: %w", err)
	}

	return nil
}

func (r *Repository) ListPositions(ctx context.Context, tripID uuid.UUID) ([]domain.Position, error) {
	ctx, cancel := context.WithTimeout(ctx, r.queryTimeout)
	defer cancel()

	const query = `
		SELECT id, trip_id, latitude, longitude, recorded_at
		FROM ` + positionsTable + `
		WHERE trip_id = $1
		ORDER BY recorded_at, id`

	rows, err := r.db(ctx).Query(ctx, query, tripID)
	if err != nil {
		return nil, fmt.Errorf("select trip positions: %w", err)
	}
	defer rows.Close()

	positions := make([]domain.Position, 0)
	for rows.Next() {
		var p domain.Position
		if err := rows.Scan(&p.ID, &p.TripID, &p.Point.Latitude, &p.Point.Longitude, &p.RecordedAt); err != nil {
			return nil, fmt.Errorf("scan trip position: %w", err)
		}
		p.RecordedAt = p.RecordedAt.UTC()
		positions = append(positions, p)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate trip positions: %w", err)
	}

	return positions, nil
}
