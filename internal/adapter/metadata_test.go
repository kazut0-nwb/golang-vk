package adapter

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"testing"
	"time"

	"my-go-app/internal/domain"
)

func TestFetchMovieOptionalMetadata(t *testing.T) {
	tests := []struct {
		name string
		json string
		want domain.Movie
	}{
		{
			name: "full",
			json: `{"id":1,"title":"Solaris","genre":"Drama","duration_minutes":167,"wikidata_id":"Q120843","poster_image_url":"https://example.test/poster.png","ratings":8.1}`,
			want: domain.Movie{
				ID: 1, Title: "Solaris", Genre: new("Drama"), DurationMinutes: new(167),
				WikidataID: new("Q120843"), PosterImageURL: new("https://example.test/poster.png"), Ratings: new(8.1),
			},
		},
		{
			name: "null",
			json: `{"id":1,"title":"Solaris","genre":null,"duration_minutes":null,"wikidata_id":null,"poster_image_url":null,"ratings":null}`,
			want: domain.Movie{ID: 1, Title: "Solaris"},
		},
		{name: "missing", json: `{"id":1,"title":"Solaris"}`, want: domain.Movie{ID: 1, Title: "Solaris"}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				_, _ = io.WriteString(w, tt.json)
			}))
			defer server.Close()
			movie, err := NewClient(server.URL, time.Second).FetchMovie(context.Background(), 1)
			if err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(movie, &tt.want) {
				t.Fatalf("movie = %+v, want %+v", movie, tt.want)
			}
		})
	}
}
