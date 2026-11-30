-- +goose Up
ALTER TABLE trips ADD COLUMN last_position_at TIMESTAMPTZ;

CREATE INDEX trips_active_stale_idx
    ON trips (COALESCE(last_position_at, started_at), id)
    WHERE status = 'active';

CREATE TABLE trip_positions (
    id          BIGSERIAL PRIMARY KEY,
    trip_id     UUID NOT NULL REFERENCES trips(id) ON DELETE CASCADE,
    latitude    DOUBLE PRECISION NOT NULL CHECK (latitude BETWEEN -90 AND 90),
    longitude   DOUBLE PRECISION NOT NULL CHECK (longitude BETWEEN -180 AND 180),
    recorded_at TIMESTAMPTZ NOT NULL,
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE INDEX trip_positions_trip_recorded_idx
    ON trip_positions (trip_id, recorded_at, id);

-- +goose Down
DROP TABLE IF EXISTS trip_positions;
DROP INDEX IF EXISTS trips_active_stale_idx;
ALTER TABLE trips DROP COLUMN IF EXISTS last_position_at;
