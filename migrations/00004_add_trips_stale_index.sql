-- +goose NO TRANSACTION
-- +goose Up
-- Индекс под выборку устаревших поездок: фильтр по статусу и порядок
-- по времени последней активности. COALESCE повторяет выражение из запроса,
-- иначе планировщик не сможет использовать индекс для сортировки.
CREATE INDEX CONCURRENTLY trips_active_last_seen_idx
    ON trips ((COALESCE(last_position_at, started_at)), id)
    WHERE status = 'active';

-- +goose Down
DROP INDEX CONCURRENTLY IF EXISTS trips_active_last_seen_idx;
