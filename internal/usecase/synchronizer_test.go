package usecase

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"

	"my-go-app/internal/domain"
	"my-go-app/internal/testutil"
)

type synchronizerTestProvider struct {
	mu          sync.Mutex
	movies      map[int]domain.Movie
	fetchErrors map[int]error
	calls       map[int]int
	active      int
	maxActive   int
	delay       time.Duration
}

func newSynchronizerTestProvider(
	movies ...domain.Movie,
) *synchronizerTestProvider {
	provider := &synchronizerTestProvider{
		movies:      make(map[int]domain.Movie),
		fetchErrors: make(map[int]error),
		calls:       make(map[int]int),
	}

	for _, movie := range movies {
		provider.movies[movie.ID] = movie
	}

	return provider
}

func (p *synchronizerTestProvider) FetchMovie(
	ctx context.Context,
	id int,
) (*domain.Movie, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	p.mu.Lock()

	p.calls[id]++
	p.active++

	if p.active > p.maxActive {
		p.maxActive = p.active
	}

	fetchErr, hasError := p.fetchErrors[id]
	movie, exists := p.movies[id]
	delay := p.delay

	p.mu.Unlock()

	defer func() {
		p.mu.Lock()
		p.active--
		p.mu.Unlock()
	}()

	if delay > 0 {
		timer := time.NewTimer(delay)
		defer timer.Stop()

		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-timer.C:
		}
	}

	if hasError {
		return nil, fetchErr
	}

	if !exists {
		return nil, domain.ErrMovieNotFound
	}

	return &movie, nil
}

func (p *synchronizerTestProvider) callCount(id int) int {
	p.mu.Lock()
	defer p.mu.Unlock()

	return p.calls[id]
}

func (p *synchronizerTestProvider) totalCalls() int {
	p.mu.Lock()
	defer p.mu.Unlock()

	total := 0
	for _, count := range p.calls {
		total += count
	}

	return total
}

func (p *synchronizerTestProvider) maxConcurrent() int {
	p.mu.Lock()
	defer p.mu.Unlock()

	return p.maxActive
}

type synchronizerTestStorage struct {
	*testutil.MovieStorage

	getMoviesErr error
	pending      map[int]bool
	saveErr      error
	saveCalls    int
	mu           sync.Mutex
}

func newSynchronizerTestStorage(
	movies ...domain.Movie,
) *synchronizerTestStorage {
	return &synchronizerTestStorage{
		MovieStorage: testutil.NewMovieStorage(movies...),
	}
}

func (s *synchronizerTestStorage) GetSyncedMovieIDs(
	ctx context.Context,
) ([]int, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	if s.getMoviesErr != nil {
		return nil, s.getMoviesErr
	}

	movies, err := s.MovieStorage.GetMovies(ctx)
	if err != nil {
		return nil, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	ids := make([]int, 0, len(movies))
	for _, movie := range movies {
		if !s.pending[movie.ID] {
			ids = append(ids, movie.ID)
		}
	}
	return ids, nil
}

func (s *synchronizerTestStorage) SaveMovie(
	ctx context.Context,
	movie *domain.Movie,
) error {
	if err := ctx.Err(); err != nil {
		return err
	}

	s.mu.Lock()
	s.saveCalls++
	saveErr := s.saveErr
	s.mu.Unlock()

	if saveErr != nil {
		return saveErr
	}

	if err := s.MovieStorage.SaveMovie(ctx, movie); err != nil {
		return err
	}
	s.mu.Lock()
	delete(s.pending, movie.ID)
	s.mu.Unlock()
	return nil
}

func (s *synchronizerTestStorage) saveCallCount() int {
	s.mu.Lock()
	defer s.mu.Unlock()

	return s.saveCalls
}

func testMovie(id int) domain.Movie {
	return domain.Movie{
		ID:       id,
		Title:    fmt.Sprintf("Movie %d", id),
		Year:     2024,
		Director: "Test Director",
	}
}

func TestMovieSynchronizerSyncSavesMissingMovies(t *testing.T) {
	provider := newSynchronizerTestProvider(
		testMovie(1),
		testMovie(2),
		testMovie(3),
		testMovie(4),
	)

	storage := newSynchronizerTestStorage(
		testMovie(1),
		testMovie(3),
	)

	synchronizer := NewMovieSynchronizer(provider, storage)

	err := synchronizer.Sync(context.Background())
	if err != nil {
		t.Fatalf("неожиданная ошибка синхронизации: %v", err)
	}

	if len(storage.Movies) != 4 {
		t.Fatalf(
			"ожидали 4 фильма в хранилище, получили %d",
			len(storage.Movies),
		)
	}

	if storage.saveCalls != 2 {
		t.Fatalf(
			"ожидали 2 сохранения, получили %d",
			storage.saveCalls,
		)
	}

	if storage.Movies[2].Title != "Movie 2" {
		t.Fatal("фильм 2 не был сохранён корректно")
	}

	if storage.Movies[4].Title != "Movie 4" {
		t.Fatal("фильм 4 не был сохранён корректно")
	}

	if provider.calls[3] != 0 {
		t.Fatal("уже существующий фильм 3 повторно запрашивался")
	}
}

func TestMovieSynchronizerSyncSkipsNotFoundMovies(t *testing.T) {
	provider := newSynchronizerTestProvider(
		testMovie(1),
		testMovie(2),
		testMovie(4),
	)

	storage := newSynchronizerTestStorage()

	synchronizer := NewMovieSynchronizer(provider, storage)

	err := synchronizer.Sync(context.Background())
	if err != nil {
		t.Fatalf("неожиданная ошибка: %v", err)
	}

	if len(storage.Movies) != 3 {
		t.Fatalf(
			"ожидали 3 фильма, получили %d",
			len(storage.Movies),
		)
	}

	if _, exists := storage.Movies[3]; exists {
		t.Fatal("несуществующий фильм 3 был сохранён")
	}

	if provider.calls[3] != 1 {
		t.Fatalf(
			"ожидали один запрос фильма 3, получили %d",
			provider.calls[3],
		)
	}
}

func TestMovieSynchronizerSyncIsIdempotent(t *testing.T) {
	provider := newSynchronizerTestProvider(
		testMovie(1),
		testMovie(2),
		testMovie(3),
	)

	storage := newSynchronizerTestStorage()

	synchronizer := NewMovieSynchronizer(provider, storage)

	if err := synchronizer.Sync(context.Background()); err != nil {
		t.Fatalf("первая синхронизация завершилась ошибкой: %v", err)
	}

	if storage.saveCalls != 3 {
		t.Fatalf("ожидали 3 сохранения, получили %d", storage.saveCalls)
	}

	if err := synchronizer.Sync(context.Background()); err != nil {
		t.Fatalf("повторная синхронизация завершилась ошибкой: %v", err)
	}

	if len(storage.Movies) != 3 {
		t.Fatalf("появились дубликаты: %d фильмов", len(storage.Movies))
	}

	if storage.saveCalls != 3 {
		t.Fatalf(
			"повторная синхронизация вызвала дополнительные сохранения: %d",
			storage.saveCalls,
		)
	}
}

func TestMovieSynchronizerSyncReturnsProviderError(t *testing.T) {
	provider := newSynchronizerTestProvider(
		testMovie(1),
		testMovie(2),
		testMovie(3),
	)

	upstreamErr := errors.New("upstream unavailable")
	provider.fetchErrors[4] = upstreamErr

	storage := newSynchronizerTestStorage()

	synchronizer := NewMovieSynchronizer(provider, storage)

	err := synchronizer.Sync(context.Background())

	if !errors.Is(err, upstreamErr) {
		t.Fatalf("ожидали ошибку внешнего источника, получили %v", err)
	}
}

func TestMovieSynchronizerSyncReturnsFetchErrorDuringDownload(
	t *testing.T,
) {
	provider := newSynchronizerTestProvider(
		testMovie(1),
		testMovie(2),
		testMovie(4),
	)

	upstreamErr := errors.New("download failed")
	provider.fetchErrors[3] = upstreamErr

	storage := newSynchronizerTestStorage()

	synchronizer := NewMovieSynchronizer(provider, storage)

	err := synchronizer.Sync(context.Background())

	if !errors.Is(err, upstreamErr) {
		t.Fatalf("ожидали ошибку загрузки, получили %v", err)
	}
}

func TestMovieSynchronizerSyncReturnsStorageReadError(t *testing.T) {
	provider := newSynchronizerTestProvider(
		testMovie(1),
		testMovie(2),
		testMovie(3),
	)

	storageErr := errors.New("database unavailable")

	storage := newSynchronizerTestStorage()
	storage.getMoviesErr = storageErr

	synchronizer := NewMovieSynchronizer(provider, storage)

	err := synchronizer.Sync(context.Background())

	if !errors.Is(err, storageErr) {
		t.Fatalf("ожидали ошибку PostgreSQL, получили %v", err)
	}
}

func TestMovieSynchronizerSyncReturnsStorageSaveError(t *testing.T) {
	provider := newSynchronizerTestProvider(
		testMovie(1),
		testMovie(2),
		testMovie(3),
	)

	storageErr := errors.New("insert failed")

	storage := newSynchronizerTestStorage()
	storage.saveErr = storageErr

	synchronizer := NewMovieSynchronizer(provider, storage)

	err := synchronizer.Sync(context.Background())

	if !errors.Is(err, storageErr) {
		t.Fatalf("ожидали ошибку сохранения, получили %v", err)
	}
}

func TestMovieSynchronizerSyncCanceled(t *testing.T) {
	provider := newSynchronizerTestProvider(testMovie(1))
	storage := newSynchronizerTestStorage()

	synchronizer := NewMovieSynchronizer(provider, storage)

	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	err := synchronizer.Sync(ctx)

	if !errors.Is(err, context.Canceled) {
		t.Fatalf("ожидали context.Canceled, получили %v", err)
	}

	if len(provider.calls) != 0 {
		t.Fatal("внешний источник вызывался после отмены контекста")
	}
}

func TestMovieSynchronizerSyncReturnsErrorWhenNoMoviesExist(
	t *testing.T,
) {
	provider := newSynchronizerTestProvider()
	storage := newSynchronizerTestStorage()

	synchronizer := NewMovieSynchronizer(provider, storage)

	err := synchronizer.Sync(context.Background())

	if !errors.Is(err, domain.ErrMovieNotFound) {
		t.Fatalf("ожидали ErrMovieNotFound, получили %v", err)
	}
}

func TestMovieSynchronizerSyncRejectsMismatchedID(t *testing.T) {
	provider := newSynchronizerTestProvider(
		testMovie(1),
	)

	provider.movies[1] = domain.Movie{
		ID:    99,
		Title: "Wrong movie",
	}

	storage := newSynchronizerTestStorage()

	synchronizer := NewMovieSynchronizer(provider, storage)

	err := synchronizer.Sync(context.Background())

	if err == nil {
		t.Fatal("ожидали ошибку несовпадения ID")
	}

	if len(storage.Movies) != 0 {
		t.Fatal("фильм с некорректным ID был сохранён")
	}
}

func TestMovieSynchronizerUsesWorkerPool(t *testing.T) {
	movies := make([]domain.Movie, 0, 20)

	for id := 1; id <= 20; id++ {
		movies = append(movies, testMovie(id))
	}

	provider := newSynchronizerTestProvider(movies...)
	provider.delay = 20 * time.Millisecond

	storage := newSynchronizerTestStorage()

	synchronizer := NewMovieSynchronizer(
		provider,
		storage,
	)

	if err := synchronizer.Sync(context.Background()); err != nil {
		t.Fatalf("ошибка синхронизации: %v", err)
	}

	maxConcurrent := provider.maxConcurrent()

	if maxConcurrent <= 1 {
		t.Fatalf(
			"ожидалась параллельная загрузка, максимум одновременно: %d",
			maxConcurrent,
		)
	}

	if maxConcurrent > defaultSyncWorkers {
		t.Fatalf(
			"превышен лимит workers: %d",
			maxConcurrent,
		)
	}

	if len(storage.Movies) != 20 {
		t.Fatalf(
			"ожидали 20 фильмов, получили %d",
			len(storage.Movies),
		)
	}
}
