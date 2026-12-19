// Package web is the HTTP layer of the MOVIQ Events monolith. It renders
// server-side HTML with html/template and serves static assets embedded in
// the binary.
package web

import (
	"bytes"
	"embed"
	"fmt"
	"html/template"
	"io/fs"
	"log/slog"
	"net/http"
	"time"

	"moviq/internal/events"
)

// contentFS holds the HTML templates and static assets compiled into the
// binary.
//
//go:embed templates/*.html static/*
var contentFS embed.FS

// templatePages lists every page template; each is parsed together with
// templates/layout.html, which defines the surrounding document.
var templatePages = []string{
	"index.html",
	"new_event.html",
	"event.html",
	"not_found.html",
}

// Server wires HTTP handlers to an events.Service.
type Server struct {
	svc       events.Service
	templates map[string]*template.Template
	now       func() time.Time
	logger    *slog.Logger
}

// New parses the embedded templates and returns a ready-to-use Server.
func New(svc events.Service, logger *slog.Logger) (*Server, error) {
	if logger == nil {
		logger = slog.Default()
	}
	s := &Server{
		svc:       svc,
		templates: make(map[string]*template.Template, len(templatePages)),
		now:       time.Now,
		logger:    logger,
	}

	funcs := template.FuncMap{
		"formatDateTime": formatDateTime,
		"formatDate":     formatDate,
	}
	for _, page := range templatePages {
		t, err := template.New("layout.html").Funcs(funcs).
			ParseFS(contentFS, "templates/layout.html", "templates/"+page)
		if err != nil {
			return nil, fmt.Errorf("parse template %s: %w", page, err)
		}
		s.templates[page] = t
	}
	return s, nil
}

// Handler returns the application router.
func (s *Server) Handler() http.Handler {
	staticFS, err := fs.Sub(contentFS, "static")
	if err != nil {
		// Cannot happen: the directory is embedded at compile time.
		panic(fmt.Sprintf("web: static assets: %v", err))
	}

	mux := http.NewServeMux()
	mux.Handle("GET /static/", http.StripPrefix("/static/", http.FileServerFS(staticFS)))
	mux.HandleFunc("GET /{$}", s.handleIndex)
	mux.HandleFunc("GET /events/new", s.handleNewEventForm)
	mux.HandleFunc("POST /events", s.handleCreateEvent)
	mux.HandleFunc("GET /events/{id}", s.handleEventPage)
	mux.HandleFunc("POST /events/{id}/signups", s.handleSignup)
	mux.HandleFunc("POST /attendees/{id}/cancel", s.handleCancel)

	return s.recoverer(mux)
}

// recoverer converts handler panics into 500 responses and log entries.
func (s *Server) recoverer(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer func() {
			if rec := recover(); rec != nil {
				s.logger.Error("panic in handler", "method", r.Method, "path", r.URL.Path, "panic", rec)
				http.Error(w, "internal server error", http.StatusInternalServerError)
			}
		}()
		next.ServeHTTP(w, r)
	})
}

// render executes page into a buffer first, so a template error never leaves
// a half-written response behind.
func (s *Server) render(w http.ResponseWriter, r *http.Request, status int, page string, data any) {
	tmpl, ok := s.templates[page]
	if !ok {
		s.logger.Error("unknown template", "page", page)
		http.Error(w, "internal server error", http.StatusInternalServerError)
		return
	}

	var buf bytes.Buffer
	if err := tmpl.ExecuteTemplate(&buf, "layout.html", data); err != nil {
		s.logger.Error("render template", "page", page, "path", r.URL.Path, "err", err)
		http.Error(w, "internal server error", http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(status)
	_, _ = w.Write(buf.Bytes())
}

// internalError logs an unexpected error and responds with 500.
func (s *Server) internalError(w http.ResponseWriter, r *http.Request, err error) {
	s.logger.Error("request failed", "method", r.Method, "path", r.URL.Path, "err", err)
	http.Error(w, "internal server error", http.StatusInternalServerError)
}

// notFound renders the friendly 404 page.
func (s *Server) notFound(w http.ResponseWriter, r *http.Request, message string) {
	s.render(w, r, http.StatusNotFound, "not_found.html", notFoundPage{
		basePage: basePage{Title: "Page not found", Now: s.now()},
		Message:  message,
	})
}

// formatDateTime renders a timestamp in the server's local zone, e.g.
// "Mon, 2 Jan 2006 · 15:04".
func formatDateTime(t time.Time) string {
	return t.Local().Format("Mon, 2 Jan 2006 · 15:04")
}

// formatDate renders the date part of a timestamp in the server's local zone.
func formatDate(t time.Time) string {
	return t.Local().Format("Mon, 2 Jan 2006")
}
