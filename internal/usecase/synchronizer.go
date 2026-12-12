package usecase

import (
	"context"
	"errors"
	"fmt"
	"log"
	"sync"
	"sync/atomic"

	"my-go-app/internal/domain"
)

const defaultSyncWorkers = 5

type movieSyncStorage interface {
	GetSyncedMovieIDs(context.Context) ([]int, error)
	SaveMovie(context.Context, *domain.Movie) error
}

type MovieSynchronizer struct {
	provider MovieProvider
	storage  movieSyncStorage
	workers  int
}

func NewMovieSynchronizer(
	provider MovieProvider,
	storage movieSyncStorage,
) *MovieSynchronizer {
	return NewMovieSynchronizerWithWorkers(
		provider,
		storage,
		defaultSyncWorkers,
	)
}

func NewMovieSynchronizerWithWorkers(
	provider MovieProvider,
	storage movieSyncStorage,
	workers int,
) *MovieSynchronizer {
	if workers <= 0 {
		workers = defaultSyncWorkers
	}

	return &MovieSynchronizer{
		provider: provider,
		storage:  storage,
		workers:  workers,
	}
}

func (s *MovieSynchronizer) Sync(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return err
	}

	lastMovie, err := s.findLastMovie(ctx)
	if err != nil {
		return fmt.Errorf(
			"не удалось определить последний фильм: %w",
			err,
		)
	}

	syncedMovieIDs, err := s.storage.GetSyncedMovieIDs(ctx)
	if err != nil {
		return fmt.Errorf(
			"не удалось получить ID синхронизированных фильмов: %w",
			err,
		)
	}

	syncedIDs := make(map[int]struct{}, len(syncedMovieIDs))

	for _, id := range syncedMovieIDs {
		syncedIDs[id] = struct{}{}
	}

	log.Printf(
		"синхронизация: последний ID на стенде — %d, уже синхронизировано фильмов — %d",
		lastMovie.ID,
		len(syncedMovieIDs),
	)

	return s.syncPendingMovies(
		ctx,
		lastMovie.ID,
		syncedIDs,
	)
}

func (s *MovieSynchronizer) syncPendingMovies(
	ctx context.Context,
	lastID int,
	syncedIDs map[int]struct{},
) error {
	workCtx, cancel := context.WithCancel(ctx)
	defer cancel()

	total := 0

	for id := 1; ; id++ {
		if _, exists := syncedIDs[id]; !exists {
			total++
		}

		if id == lastID {
			break
		}
	}

	log.Printf(
		"синхронизация: запланировано проверить %d ID, workers: %d",
		total,
		s.workers,
	)

	jobs := make(chan int, s.workers)

	var wg sync.WaitGroup
	var errOnce sync.Once
	var syncErr error

	var processed int64
	var saved int64
	var notFound int64

	for workerID := 0; workerID < s.workers; workerID++ {
		wg.Add(1)

		go func() {
			defer wg.Done()

			for {
				select {
				case <-workCtx.Done():
					return

				case id, ok := <-jobs:
					if !ok {
						return
					}

					wasSaved, err := s.syncMovie(workCtx, id)

					if err != nil {
						if workCtx.Err() != nil {
							return
						}

						errOnce.Do(func() {
							syncErr = fmt.Errorf(
								"ошибка обработки фильма %d: %w",
								id,
								err,
							)

							cancel()
						})

						return
					}

					if wasSaved {
						atomic.AddInt64(&saved, 1)
					} else {
						atomic.AddInt64(&notFound, 1)
					}

					done := atomic.AddInt64(&processed, 1)

					if done%100 == 0 || done == int64(total) {
						log.Printf(
							"синхронизация: обработано %d/%d ID, сохранено: %d, отсутствует: %d",
							done,
							total,
							atomic.LoadInt64(&saved),
							atomic.LoadInt64(&notFound),
						)
					}
				}
			}
		}()
	}

feedJobs:
	for id := 1; ; id++ {
		if ctx.Err() != nil {
			break
		}

		if _, exists := syncedIDs[id]; !exists {
			select {
			case <-workCtx.Done():
				break feedJobs

			case jobs <- id:
			}
		}

		if id == lastID {
			break
		}
	}

	close(jobs)

	wg.Wait()

	log.Printf(
		"синхронизация завершена: обработано %d/%d ID, сохранено: %d, отсутствует: %d",
		atomic.LoadInt64(&processed),
		total,
		atomic.LoadInt64(&saved),
		atomic.LoadInt64(&notFound),
	)

	if syncErr != nil {
		return syncErr
	}

	if err := ctx.Err(); err != nil {
		return err
	}

	return nil
}

func (s *MovieSynchronizer) syncMovie(
	ctx context.Context,
	id int,
) (bool, error) {
	movie, err := s.fetchMovie(ctx, id)

	if errors.Is(err, domain.ErrMovieNotFound) {
		return false, nil
	}

	if err != nil {
		return false, fmt.Errorf(
			"не удалось получить фильм: %w",
			err,
		)
	}

	if err := s.storage.SaveMovie(ctx, movie); err != nil {
		return false, fmt.Errorf(
			"не удалось сохранить фильм %d: %w",
			id,
			err,
		)
	}

	return true, nil
}

func (s *MovieSynchronizer) fetchMovie(
	ctx context.Context,
	id int,
) (*domain.Movie, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	movie, err := s.provider.FetchMovie(ctx, id)
	if err != nil {
		return nil, err
	}

	if movie == nil {
		return nil, fmt.Errorf(
			"внешний клиент вернул пустой фильм %d",
			id,
		)
	}

	if movie.ID == 0 {
		movie.ID = id
	}

	if movie.ID != id {
		return nil, fmt.Errorf(
			"ID полученного фильма %d не совпадает с запрошенным %d",
			movie.ID,
			id,
		)
	}

	return movie, nil
}

func (s *MovieSynchronizer) findLastMovie(
	ctx context.Context,
) (*domain.Movie, error) {
	fetch := func(id int) (*domain.Movie, error) {
		return s.fetchMovie(ctx, id)
	}

	last, err := fetch(1)
	if err != nil {
		return nil, fmt.Errorf(
			"не удалось получить первый фильм: %w",
			err,
		)
	}

	left, right := 1, 2
	maxInt := int(^uint(0) >> 1)

	for {
		movie, err := fetch(right)

		if errors.Is(err, domain.ErrMovieNotFound) {
			break
		}

		if err != nil {
			return nil, fmt.Errorf(
				"ошибка проверки фильма %d: %w",
				right,
				err,
			)
		}

		last = movie
		left = right

		if right > maxInt/2 {
			return nil, errors.New(
				"слишком большой идентификатор последнего фильма",
			)
		}

		right *= 2
	}

	for right-left > 1 {
		mid := left + (right-left)/2

		movie, err := fetch(mid)

		if errors.Is(err, domain.ErrMovieNotFound) {
			right = mid
			continue
		}

		if err != nil {
			return nil, fmt.Errorf(
				"ошибка проверки фильма %d: %w",
				mid,
				err,
			)
		}

		last = movie
		left = mid
	}

	return last, nil
}
