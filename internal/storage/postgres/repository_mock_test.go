package postgres

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"

	"my-go-app/internal/domain"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

type movieDBStub struct {
	exec  func(string, []any) error
	query func(string, []any) (pgx.Rows, error)
	row   func(string, []any) pgx.Row
}

func (db movieDBStub) Exec(_ context.Context, sql string, args ...any) (pgconn.CommandTag, error) {
	return pgconn.CommandTag{}, db.exec(sql, args)
}

func (db movieDBStub) Query(_ context.Context, sql string, args ...any) (pgx.Rows, error) {
	return db.query(sql, args)
}

func (db movieDBStub) QueryRow(_ context.Context, sql string, args ...any) pgx.Row {
	return db.row(sql, args)
}

type movieRow struct {
	values []any
	err    error
}

func (row movieRow) Scan(destinations ...any) error {
	if row.err != nil {
		return row.err
	}
	if len(destinations) != len(row.values) {
		return errors.New("incorrect number of scan destinations")
	}
	for i, value := range row.values {
		destination := reflect.ValueOf(destinations[i]).Elem()
		if value == nil {
			destination.SetZero()
		} else {
			destination.Set(reflect.ValueOf(value))
		}
	}
	return nil
}

type movieRows struct {
	pgx.Rows
	rows []movieRow
	next int
}

func (rows *movieRows) Close() {}

func (rows *movieRows) Err() error { return nil }

func (rows *movieRows) Next() bool {
	if rows.next == len(rows.rows) {
		return false
	}
	rows.next++
	return true
}

func (rows *movieRows) Scan(destinations ...any) error {
	return rows.rows[rows.next-1].Scan(destinations...)
}

func TestMovieRepositoryMetadata(t *testing.T) {
	movie := domain.Movie{
		ID: 1, Title: "Solaris", Year: 1972, Director: "Andrei Tarkovsky",
		Genre: new("Drama"), DurationMinutes: new(167), WikidataID: new("Q120843"),
		PosterImageURL: new("https://example.test/poster.png"), Ratings: new(8.1),
	}
	values := []any{movie.ID, movie.Title, movie.Year, movie.Director, movie.Genre, movie.DurationMinutes, movie.WikidataID, movie.PosterImageURL, movie.Ratings}
	row := movieRow{values: values}
	legacy := domain.Movie{ID: 2, Title: "Stalker", Year: 1979, Director: movie.Director}
	legacyRow := movieRow{values: []any{legacy.ID, legacy.Title, legacy.Year, legacy.Director, nil, nil, nil, nil, nil}}

	repo := NewMovieRepository(movieDBStub{
		exec: func(sql string, args []any) error {
			if !strings.Contains(sql, "INSERT INTO movies") || !strings.Contains(sql, "INSERT INTO movie_metadata_sync") {
				t.Errorf("upsert must save the movie and mark it synchronized: %s", sql)
			}
			if !reflect.DeepEqual(args, values) {
				t.Errorf("upsert arguments = %v, want %v", args, values)
			}
			return nil
		},
		query: func(sql string, args []any) (pgx.Rows, error) {
			switch {
			case strings.Contains(sql, "FROM movie_metadata_sync"):
				return &movieRows{rows: []movieRow{{values: []any{1}}}}, nil
			case strings.Contains(sql, "WHERE id = ANY"):
				if !reflect.DeepEqual(args, []any{[]int32{1, 1}}) {
					t.Errorf("batch query arguments = %v", args)
				}
				return &movieRows{rows: []movieRow{row}}, nil
			default:
				return &movieRows{rows: []movieRow{row, legacyRow}}, nil
			}
		},
		row: func(sql string, args []any) pgx.Row {
			if strings.Contains(sql, "WHERE id") && !reflect.DeepEqual(args, []any{1}) {
				t.Errorf("query by ID arguments = %v", args)
			}
			return row
		},
	})
	ctx := context.Background()
	if err := repo.SaveMovie(ctx, &movie); err != nil {
		t.Fatal(err)
	}
	byID, err := repo.GetMovieByID(ctx, 1)
	if err != nil || !reflect.DeepEqual(byID, &movie) {
		t.Fatalf("movie by ID = %+v, %v", byID, err)
	}
	last, err := repo.GetLastMovie(ctx)
	if err != nil || !reflect.DeepEqual(last, &movie) {
		t.Fatalf("last movie = %+v, %v", last, err)
	}
	movies, err := repo.GetMovies(ctx)
	if err != nil || !reflect.DeepEqual(movies, []domain.Movie{movie, legacy}) {
		t.Fatalf("all movies = %+v, %v", movies, err)
	}
	movies, err = repo.GetMoviesByIDs(ctx, []int{1, 1})
	if err != nil || !reflect.DeepEqual(movies, []domain.Movie{movie}) {
		t.Fatalf("movies by ID = %+v, %v", movies, err)
	}
	movies, err = repo.GetMoviesByIDs(ctx, nil)
	if err != nil || movies == nil || len(movies) != 0 {
		t.Fatalf("empty movie selection = %+v, %v", movies, err)
	}
	synced, err := repo.GetSyncedMovieIDs(ctx)
	if err != nil || !reflect.DeepEqual(synced, []int{1}) {
		t.Fatalf("synced IDs = %v, %v", synced, err)
	}
}

func TestMovieRepositoryDependencyErrors(t *testing.T) {
	ctx := context.Background()
	dbErr := errors.New("database unavailable")
	rowErr := pgx.ErrNoRows
	repo := NewMovieRepository(movieDBStub{
		exec:  func(string, []any) error { return dbErr },
		query: func(string, []any) (pgx.Rows, error) { return nil, dbErr },
		row:   func(string, []any) pgx.Row { return movieRow{err: rowErr} },
	})
	if err := repo.SaveMovie(ctx, &domain.Movie{ID: 1}); !errors.Is(err, dbErr) {
		t.Fatalf("save error = %v", err)
	}
	if _, err := repo.GetMovieByID(ctx, 9); !errors.Is(err, domain.ErrMovieNotFound) {
		t.Fatalf("missing movie error = %v", err)
	}
	if _, err := repo.GetLastMovie(ctx); !errors.Is(err, domain.ErrMovieNotFound) {
		t.Fatalf("empty catalog error = %v", err)
	}
	rowErr = dbErr
	if _, err := repo.GetMovieByID(ctx, 1); !errors.Is(err, dbErr) {
		t.Fatalf("read movie error = %v", err)
	}
	if _, err := repo.GetLastMovie(ctx); !errors.Is(err, dbErr) {
		t.Fatalf("last movie error = %v", err)
	}
	if _, err := repo.GetMovies(ctx); !errors.Is(err, dbErr) {
		t.Fatalf("list error = %v", err)
	}
	if _, err := repo.GetMoviesByIDs(ctx, []int{1}); !errors.Is(err, dbErr) {
		t.Fatalf("batch read error = %v", err)
	}
	if _, err := repo.GetSyncedMovieIDs(ctx); !errors.Is(err, dbErr) {
		t.Fatalf("synced IDs error = %v", err)
	}
}

func TestNewPoolInvalidConfiguration(t *testing.T) {
	for _, dsn := range []string{"", "://invalid"} {
		if _, err := NewPool(context.Background(), dsn); err == nil {
			t.Errorf("invalid PostgreSQL configuration accepted: %q", dsn)
		}
	}
}
