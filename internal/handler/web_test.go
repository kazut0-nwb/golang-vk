package handler

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"my-go-app/internal/domain"
)

type webSearchFunc func(context.Context, string) ([]domain.Movie, error)

func (search webSearchFunc) Search(ctx context.Context, query string) ([]domain.Movie, error) {
	return search(ctx, query)
}

func TestWebSearch(t *testing.T) {
	tests := []struct {
		name   string
		path   string
		query  string
		want   string
		status int
		movies []domain.Movie
		err    error
	}{
		{name: "form", path: "/", status: http.StatusOK, want: `action="/results" method="GET"`},
		{
			name: "results", path: "/results?q=+Tarkovsky+", query: "Tarkovsky",
			status: http.StatusOK, want: "Solaris &lt;1972&gt;",
			movies: []domain.Movie{
				{Title: "Solaris <1972>", Year: 1972, Director: "Andrei Tarkovsky", Genre: new("Drama"), Ratings: new(8.1)},
			},
		},
		{name: "no matches", path: "/results?q=Unknown", query: "Unknown", status: http.StatusOK, want: "ничего не найдено"},
		{name: "empty input", path: "/results?q=+", status: http.StatusBadRequest, want: "Введите название фильма"},
		{
			name: "search failure", path: "/results?q=Solaris", query: "Solaris",
			status: http.StatusInternalServerError, want: "Поиск временно недоступен", err: errors.New("private dependency error"),
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			searches := 0
			mux := http.NewServeMux()
			NewHTTPHandler(nil, webSearchFunc(func(_ context.Context, query string) ([]domain.Movie, error) {
				searches++
				if query != tt.query {
					t.Errorf("query = %q, want %q", query, tt.query)
				}
				return tt.movies, tt.err
			})).RegisterRoutes(mux)

			recorder := httptest.NewRecorder()
			mux.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, tt.path, nil))
			body := recorder.Body.String()
			if recorder.Code != tt.status || !strings.HasPrefix(recorder.Header().Get("Content-Type"), "text/html") {
				t.Fatalf("status = %d, content type = %q", recorder.Code, recorder.Header().Get("Content-Type"))
			}
			if !strings.Contains(body, tt.want) || !strings.Contains(body, `name="q"`) ||
				strings.Contains(body, "<1972>") || strings.Contains(body, "private dependency error") {
				t.Fatalf("unexpected HTML: %s", body)
			}
			wantSearches := 0
			if tt.query != "" {
				wantSearches = 1
			}
			if searches != wantSearches {
				t.Errorf("search calls = %d, want %d", searches, wantSearches)
			}
		})
	}
}
