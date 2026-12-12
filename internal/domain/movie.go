package domain

import "errors"

var (
	ErrInvalidRange  = errors.New("некорректный диапазон фильмов")
	ErrMovieNotFound = errors.New("фильм не найден на стенде")
)

type Movie struct {
	ID              int      `json:"id"`
	Title           string   `json:"title"`
	Year            int      `json:"year"`
	Director        string   `json:"director"`
	Genre           *string  `json:"genre,omitempty"`
	DurationMinutes *int     `json:"duration_minutes,omitempty"`
	WikidataID      *string  `json:"wikidata_id,omitempty"`
	PosterImageURL  *string  `json:"poster_image_url,omitempty"`
	Ratings         *float64 `json:"ratings,omitempty"`
}
