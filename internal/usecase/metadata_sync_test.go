package usecase

import (
	"context"
	"reflect"
	"testing"

	"my-go-app/internal/domain"
)

func TestMovieSynchronizerBackfillsExistingMovies(t *testing.T) {
	legacy := domain.Movie{ID: 1, Title: "Solaris", Year: 1972, Director: "Andrei Tarkovsky"}
	enriched := legacy
	enriched.Genre = new("Drama")
	enriched.DurationMinutes = new(167)
	enriched.WikidataID = new("Q120843")
	enriched.PosterImageURL = new("https://example.test/poster.png")
	enriched.Ratings = new(8.1)

	withoutMetadata := domain.Movie{ID: 2, Title: "Stalker", Year: 1979, Director: "Andrei Tarkovsky"}
	provider := newSynchronizerTestProvider(enriched, withoutMetadata)
	storage := newSynchronizerTestStorage(legacy)
	storage.pending = map[int]bool{legacy.ID: true}

	synchronizer := NewMovieSynchronizerWithWorkers(provider, storage, 2)
	ctx := context.Background()
	if err := synchronizer.Sync(ctx); err != nil {
		t.Fatal(err)
	}
	movies, err := storage.GetMovies(ctx)
	if err != nil || !reflect.DeepEqual(movies, []domain.Movie{enriched, withoutMetadata}) {
		t.Fatalf("catalog after sync = %+v, %v", movies, err)
	}

	if err := synchronizer.Sync(ctx); err != nil {
		t.Fatal(err)
	}
	if saves := storage.saveCallCount(); saves != 2 {
		t.Fatalf("saved %d times, want each movie saved once", saves)
	}
}
