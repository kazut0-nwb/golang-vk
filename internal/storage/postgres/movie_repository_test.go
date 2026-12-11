package postgres

import (
	"context"
	"fmt"
	"os"
	"reflect"
	"testing"
	"time"

	"my-go-app/internal/domain"
	appmigrations "my-go-app/migrations"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/jackc/pgx/v5/stdlib"
	"github.com/pressly/goose/v3"
)

func newTestPool(t *testing.T) *pgxpool.Pool {
	t.Helper()

	databaseURL := os.Getenv("TEST_DATABASE_URL")
	if databaseURL == "" {
		t.Skip("TEST_DATABASE_URL не задан")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	admin, err := NewPool(ctx, databaseURL)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(admin.Close)

	schema := fmt.Sprintf("catalog_test_%d_%d", os.Getpid(), time.Now().UnixNano())
	quoted := pgx.Identifier{schema}.Sanitize()
	if _, err := admin.Exec(ctx, "CREATE SCHEMA "+quoted); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if _, err := admin.Exec(ctx, "DROP SCHEMA "+quoted+" CASCADE"); err != nil {
			t.Errorf("не удалось удалить тестовую схему %s: %v", schema, err)
		}
	})

	config := admin.Config()
	config.ConnConfig.RuntimeParams["search_path"] = schema
	pool, err := pgxpool.NewWithConfig(ctx, config)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	return pool
}

func setupTestRepository(t *testing.T) *MovieRepository {
	t.Helper()
	pool := newTestPool(t)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := RunMigrations(ctx, pool); err != nil {
		t.Fatal(err)
	}
	return NewMovieRepository(pool)
}

func TestMetadataMigrationPreservesExistingMovies(t *testing.T) {
	pool := newTestPool(t)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	db := stdlib.OpenDB(*pool.Config().ConnConfig)
	provider, err := goose.NewProvider(goose.DialectPostgres, db, appmigrations.FS)
	if err != nil {
		_ = db.Close()
		t.Fatal(err)
	}
	defer provider.Close()
	if _, err := provider.UpTo(ctx, 1); err != nil {
		t.Fatal(err)
	}

	if _, err := pool.Exec(ctx, "INSERT INTO movies (id, title, year, director) VALUES (1, 'Solaris', 1972, 'Andrei Tarkovsky')"); err != nil {
		t.Fatal(err)
	}
	if err := RunMigrations(ctx, pool); err != nil {
		t.Fatal(err)
	}
	repo := NewMovieRepository(pool)
	legacy := domain.Movie{ID: 1, Title: "Solaris", Year: 1972, Director: "Andrei Tarkovsky"}
	movie, err := repo.GetMovieByID(ctx, legacy.ID)
	if err != nil || !reflect.DeepEqual(movie, &legacy) {
		t.Fatalf("movie after migration = %+v, %v", movie, err)
	}
	synced, err := repo.GetSyncedMovieIDs(ctx)
	if err != nil || len(synced) != 0 {
		t.Fatalf("sync state after migration = %v, %v", synced, err)
	}

	legacy.Genre = new("Drama")
	legacy.DurationMinutes = new(167)
	legacy.WikidataID = new("Q120843")
	legacy.PosterImageURL = new("https://example.test/poster.png")
	legacy.Ratings = new(8.1)
	if err := repo.SaveMovie(ctx, &legacy); err != nil {
		t.Fatal(err)
	}
	movie, err = repo.GetMovieByID(ctx, legacy.ID)
	if err != nil || !reflect.DeepEqual(movie, &legacy) {
		t.Fatalf("movie after backfill = %+v, %v", movie, err)
	}
	synced, err = repo.GetSyncedMovieIDs(ctx)
	if err != nil || !reflect.DeepEqual(synced, []int{legacy.ID}) {
		t.Fatalf("sync state after backfill = %v, %v", synced, err)
	}
}

func TestSaveAndGetMovie(t *testing.T) {
	repo := setupTestRepository(t)
	ctx := context.Background()

	expected := &domain.Movie{
		ID:       1,
		Title:    "To Rome with Love",
		Year:     2012,
		Director: "Woody Allen",
	}

	if err := repo.SaveMovie(ctx, expected); err != nil {
		t.Fatalf("ошибка сохранения фильма: %v", err)
	}

	actual, err := repo.GetMovieByID(ctx, expected.ID)
	if err != nil {
		t.Fatalf("ошибка получения фильма: %v", err)
	}

	if *actual != *expected {
		t.Errorf("ожидался фильм %+v, получен %+v", expected, actual)
	}
}

func TestSaveMovieDoesNotCreateDuplicates(t *testing.T) {
	repo := setupTestRepository(t)
	ctx := context.Background()

	movie := &domain.Movie{
		ID:       1,
		Title:    "Godzilla",
		Year:     1998,
		Director: "Roland Emmerich",
	}

	if err := repo.SaveMovie(ctx, movie); err != nil {
		t.Fatalf("ошибка первого сохранения: %v", err)
	}

	updated := &domain.Movie{
		ID:       1,
		Title:    "Godzilla Updated",
		Year:     1999,
		Director: "Roland Emmerich",
	}

	if err := repo.SaveMovie(ctx, updated); err != nil {
		t.Fatalf("ошибка повторного сохранения: %v", err)
	}

	movies, err := repo.GetMovies(ctx)
	if err != nil {
		t.Fatalf("ошибка получения списка фильмов: %v", err)
	}

	if len(movies) != 1 {
		t.Fatalf("ожидался один фильм, получено: %d", len(movies))
	}

	if movies[0].Title != updated.Title {
		t.Errorf("название не обновилось: %s", movies[0].Title)
	}
}

func TestGetLastMovie(t *testing.T) {
	repo := setupTestRepository(t)
	ctx := context.Background()

	movies := []domain.Movie{
		{ID: 1, Title: "Movie 1", Year: 2000, Director: "Director 1"},
		{ID: 2, Title: "Movie 2", Year: 2001, Director: "Director 2"},
		{ID: 3, Title: "Movie 3", Year: 2002, Director: "Director 3"},
	}

	for i := range movies {
		if err := repo.SaveMovie(ctx, &movies[i]); err != nil {
			t.Fatalf("ошибка сохранения фильма: %v", err)
		}
	}

	last, err := repo.GetLastMovie(ctx)
	if err != nil {
		t.Fatalf("ошибка получения последнего фильма: %v", err)
	}

	if last.ID != 3 {
		t.Errorf("ожидался ID 3, получен %d", last.ID)
	}
}

func TestGetMovieByIDNotFound(t *testing.T) {
	repo := setupTestRepository(t)
	ctx := context.Background()

	_, err := repo.GetMovieByID(ctx, 999)

	if err != domain.ErrMovieNotFound {
		t.Errorf("ожидалась ErrMovieNotFound, получена %v", err)
	}
}

func TestGetMoviesByIDs(t *testing.T) {
	repo := setupTestRepository(t)
	ctx := context.Background()

	movies := []domain.Movie{
		{ID: 1, Title: "Solaris", Year: 1972, Director: "Andrei Tarkovsky"},
		{ID: 2, Title: "Stalker", Year: 1979, Director: "Andrei Tarkovsky"},
		{ID: 3, Title: "The Godfather", Year: 1972, Director: "Francis Ford Coppola"},
	}

	for i := range movies {
		if err := repo.SaveMovie(ctx, &movies[i]); err != nil {
			t.Fatalf("ошибка сохранения фильма: %v", err)
		}
	}

	result, err := repo.GetMoviesByIDs(
		ctx,
		[]int{3, 1, 999, 3},
	)
	if err != nil {
		t.Fatalf("ошибка получения фильмов: %v", err)
	}

	if len(result) != 2 {
		t.Fatalf(
			"ожидали 2 фильма, получили %d",
			len(result),
		)
	}

	if result[0].ID != 1 || result[1].ID != 3 {
		t.Fatalf(
			"неверный результат: %+v",
			result,
		)
	}
}

func TestGetMoviesByIDsEmpty(t *testing.T) {
	repo := setupTestRepository(t)

	result, err := repo.GetMoviesByIDs(
		context.Background(),
		[]int{},
	)
	if err != nil {
		t.Fatalf("неожиданная ошибка: %v", err)
	}

	if result == nil {
		t.Fatal("ожидался пустой массив, получен nil")
	}

	if len(result) != 0 {
		t.Fatalf("ожидали 0 фильмов, получили %d", len(result))
	}
}
