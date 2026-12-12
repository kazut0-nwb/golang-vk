package usecase

import (
	"context"

	"my-go-app/internal/domain"
)

type MovieUseCase interface {
	LoadMovies(
		ctx context.Context,
		from, to int,
	) (RangeResult, error)

	GetLastMovie(
		ctx context.Context,
	) (*domain.Movie, error)
}

var _ MovieUseCase = (*Service)(nil)

type MovieSearchUseCase interface {
	Search(
		ctx context.Context,
		query string,
	) ([]domain.Movie, error)
}
