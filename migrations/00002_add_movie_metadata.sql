-- +goose Up
ALTER TABLE movies
    ADD COLUMN genre TEXT,
    ADD COLUMN duration_minutes INTEGER,
    ADD COLUMN wikidata_id TEXT,
    ADD COLUMN poster_image_url TEXT,
    ADD COLUMN ratings DOUBLE PRECISION;

CREATE TABLE movie_metadata_sync (
    movie_id INTEGER PRIMARY KEY REFERENCES movies(id) ON DELETE CASCADE
);

-- +goose Down
DROP TABLE movie_metadata_sync;

ALTER TABLE movies
    DROP COLUMN genre,
    DROP COLUMN duration_minutes,
    DROP COLUMN wikidata_id,
    DROP COLUMN poster_image_url,
    DROP COLUMN ratings;