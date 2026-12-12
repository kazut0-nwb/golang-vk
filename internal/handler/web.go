package handler

import (
	"bytes"
	"embed"
	"html/template"
	"log"
	"net/http"
	"strings"

	"my-go-app/internal/domain"
)

//go:embed templates/*.html
var searchTemplatesFS embed.FS

var searchTemplates = template.Must(template.ParseFS(searchTemplatesFS, "templates/*.html"))

type searchPage struct {
	Query   string
	Movies  []domain.Movie
	Message string
}

func (h *HTTPHandler) showSearchForm(w http.ResponseWriter, _ *http.Request) {
	renderSearchPage(w, http.StatusOK, "search.html", searchPage{})
}

func (h *HTTPHandler) showSearchResults(w http.ResponseWriter, r *http.Request) {
	page := searchPage{Query: strings.TrimSpace(r.URL.Query().Get("q"))}
	if page.Query == "" {
		page.Message = "Введите название фильма или имя режиссёра."
		renderSearchPage(w, http.StatusBadRequest, "results.html", page)
		return
	}
	if h.searchService == nil {
		page.Message = "Поиск временно недоступен."
		renderSearchPage(w, http.StatusInternalServerError, "results.html", page)
		return
	}

	movies, err := h.searchService.Search(r.Context(), page.Query)
	if err != nil {
		log.Printf("ошибка HTML-поиска: %v", err)
		page.Message = "Поиск временно недоступен. Попробуйте ещё раз."
		renderSearchPage(w, http.StatusInternalServerError, "results.html", page)
		return
	}
	page.Movies = movies
	renderSearchPage(w, http.StatusOK, "results.html", page)
}

func renderSearchPage(w http.ResponseWriter, status int, name string, page searchPage) {
	var body bytes.Buffer
	if err := searchTemplates.ExecuteTemplate(&body, name, page); err != nil {
		log.Printf("ошибка HTML-шаблона %s: %v", name, err)
		http.Error(w, "не удалось сформировать HTML", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(status)
	_, _ = body.WriteTo(w)
}
