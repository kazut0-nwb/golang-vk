package postgres

import (
	"context"
	"fmt"

	"my-go-app/internal/domain"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

const movieColumns = "id, title, year, director, genre, duration_minutes, wikidata_id, poster_image_url, ratings"

type movieDB interface {
	Exec(context.Context, string, ...any) (pgconn.CommandTag, error)
	Query(context.Context, string, ...any) (pgx.Rows, error)
	QueryRow(context.Context, string, ...any) pgx.Row
}

type MovieRepository struct {
	pool movieDB
}

func NewMovieRepository(pool movieDB) *MovieRepository {
	return &MovieRepository{
		pool: pool,
	}
}

func (r *MovieRepository) SaveMovie(ctx context.Context, movie *domain.Movie) error {
	query := `
		WITH saved AS (
			INSERT INTO movies (` + movieColumns + `)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)
			ON CONFLICT (id) DO UPDATE SET
				title = EXCLUDED.title,
				year = EXCLUDED.year,
				director = EXCLUDED.director,
				genre = EXCLUDED.genre,
				duration_minutes = EXCLUDED.duration_minutes,
				wikidata_id = EXCLUDED.wikidata_id,
				poster_image_url = EXCLUDED.poster_image_url,
				ratings = EXCLUDED.ratings
			RETURNING id
		)
		INSERT INTO movie_metadata_sync (movie_id)
		SELECT id FROM saved
		ON CONFLICT (movie_id) DO NOTHING
	`

	_, err := r.pool.Exec(ctx, query,
		movie.ID, movie.Title, movie.Year, movie.Director,
		movie.Genre, movie.DurationMinutes, movie.WikidataID,
		movie.PosterImageURL, movie.Ratings,
	)
	if err != nil {
		return fmt.Errorf("не удалось сохранить фильм %d: %w", movie.ID, err)
	}

	return nil
}

func (r *MovieRepository) GetMovieByID(
	ctx context.Context,
	id int,
) (*domain.Movie, error) {
	query := `
		SELECT ` + movieColumns + `
		FROM movies
		WHERE id = $1
	`

	var movie domain.Movie

	err := scanMovie(r.pool.QueryRow(ctx, query, id), &movie)

	if err != nil {
		if err == pgx.ErrNoRows {
			return nil, domain.ErrMovieNotFound
		}

		return nil, fmt.Errorf("не удалось получить фильм %d: %w", id, err)
	}

	return &movie, nil
}

func (r *MovieRepository) GetLastMovie(
	ctx context.Context,
) (*domain.Movie, error) {
	query := `
		SELECT ` + movieColumns + `
		FROM movies
		ORDER BY id DESC
		LIMIT 1
	`

	var movie domain.Movie

	err := scanMovie(r.pool.QueryRow(ctx, query), &movie)

	if err != nil {
		if err == pgx.ErrNoRows {
			return nil, domain.ErrMovieNotFound
		}

		return nil, fmt.Errorf("не удалось получить последний фильм: %w", err)
	}

	return &movie, nil
}

func (r *MovieRepository) GetMovies(
	ctx context.Context,
) ([]domain.Movie, error) {
	query := `
		SELECT ` + movieColumns + `
		FROM movies
		ORDER BY id
	`

	rows, err := r.pool.Query(ctx, query)
	if err != nil {
		return nil, fmt.Errorf("не удалось получить фильмы: %w", err)
	}
	defer rows.Close()

	movies := make([]domain.Movie, 0)

	for rows.Next() {
		var movie domain.Movie

		if err := scanMovie(rows, &movie); err != nil {
			return nil, fmt.Errorf("ошибка чтения фильма: %w", err)
		}

		movies = append(movies, movie)
	}

	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("ошибка обхода результатов: %w", err)
	}

	return movies, nil
}

func (r *MovieRepository) GetMoviesByIDs(
	ctx context.Context,
	ids []int,
) ([]domain.Movie, error) {
	movies := make([]domain.Movie, 0)

	if len(ids) == 0 {
		return movies, nil
	}

	movieIDs := make([]int32, len(ids))
	for i, id := range ids {
		movieIDs[i] = int32(id)
	}

	query := `
		SELECT ` + movieColumns + `
		FROM movies
		WHERE id = ANY($1::integer[])
		ORDER BY id
	`

	rows, err := r.pool.Query(ctx, query, movieIDs)
	if err != nil {
		return nil, fmt.Errorf(
			"не удалось получить фильмы по ID: %w",
			err,
		)
	}
	defer rows.Close()

	for rows.Next() {
		var movie domain.Movie

		if err := scanMovie(rows, &movie); err != nil {
			return nil, fmt.Errorf(
				"ошибка чтения фильма: %w",
				err,
			)
		}

		movies = append(movies, movie)
	}

	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf(
			"ошибка обхода результатов: %w",
			err,
		)
	}

	return movies, nil
}

func (r *MovieRepository) GetSyncedMovieIDs(ctx context.Context) ([]int, error) {
	rows, err := r.pool.Query(ctx, `SELECT movie_id FROM movie_metadata_sync`)
	if err != nil {
		return nil, fmt.Errorf("не удалось получить ID синхронизированных фильмов: %w", err)
	}
	return pgx.CollectRows(rows, pgx.RowTo[int])
}

func scanMovie(row pgx.Row, movie *domain.Movie) error {
	return row.Scan(
		&movie.ID, &movie.Title, &movie.Year, &movie.Director,
		&movie.Genre, &movie.DurationMinutes, &movie.WikidataID,
		&movie.PosterImageURL, &movie.Ratings,
	)
}
