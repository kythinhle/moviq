package web

import (
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"moviq/internal/events"
)

// basePage carries the data every page needs. Page-specific structs embed
// it, so templates can always reference .Title, .Now and .Flash.
type basePage struct {
	Title string
	Now   time.Time
	Flash *flashMessage
}

// flashMessage is a one-shot notice shown after a redirect (POST -> 303 ->
// GET). Because the sample has no sessions, mutations put a small typed code
// in the redirect query string and flashFromQuery turns it into a message.
type flashMessage struct {
	Kind   string // "success" or "error"
	Text   string
	Detail string
}

// flashFromQuery maps the typed flash code in the query string to a message.
// Only known codes produce output; unknown or missing codes yield nil.
func flashFromQuery(r *http.Request) *flashMessage {
	switch r.URL.Query().Get("flash") {
	case "event_created":
		return &flashMessage{
			Kind: "success",
			Text: "Event created. Share this page so people can sign up.",
		}
	default:
		return nil
	}
}

// ---------------------------------------------------------------- index ---

type indexPage struct {
	basePage
	Events []events.Event
}

func (s *Server) handleIndex(w http.ResponseWriter, r *http.Request) {
	list, err := s.svc.ListEvents(r.Context())
	if err != nil {
		s.internalError(w, r, err)
		return
	}
	s.render(w, r, http.StatusOK, "index.html", indexPage{
		basePage: basePage{Title: "Events", Now: s.now()},
		Events:   list,
	})
}

// ------------------------------------------------------- create an event ---

type newEventForm struct {
	Title    string
	StartsAt string
	Capacity string
}

type newEventPage struct {
	basePage
	Form        newEventForm
	FieldErrors map[string]string
}

func (s *Server) handleNewEventForm(w http.ResponseWriter, r *http.Request) {
	s.render(w, r, http.StatusOK, "new_event.html", newEventPage{
		basePage:    basePage{Title: "Create event", Now: s.now()},
		FieldErrors: map[string]string{},
	})
}

func (s *Server) handleCreateEvent(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}

	form := newEventForm{
		Title:    r.PostFormValue("title"),
		StartsAt: r.PostFormValue("starts_at"),
		Capacity: r.PostFormValue("capacity"),
	}

	now := s.now()
	input, fieldErrors := parseCreateEventForm(form, now)
	if len(fieldErrors) == 0 {
		created, err := s.svc.CreateEvent(r.Context(), input)
		var verr *events.ValidationError
		switch {
		case err == nil:
			// Redirect after POST so a refresh cannot create duplicates.
			http.Redirect(w, r, "/events/"+created.ID+"?flash=event_created", http.StatusSeeOther)
			return
		case errors.As(err, &verr):
			// Service-level validation mirrors the form-level checks; merge
			// any messages the form parser did not already produce.
			for _, f := range verr.Fields {
				if _, exists := fieldErrors[f.Field]; !exists {
					fieldErrors[f.Field] = f.Message
				}
			}
		default:
			s.internalError(w, r, err)
			return
		}
	}

	s.render(w, r, http.StatusUnprocessableEntity, "new_event.html", newEventPage{
		basePage:    basePage{Title: "Create event", Now: now},
		Form:        form,
		FieldErrors: fieldErrors,
	})
}

// parseCreateEventForm converts raw form strings into a CreateEventInput and
// collects per-field error messages. Format problems (an unparseable date or
// capacity) are reported here; business rules (future date, ranges) are
// checked by events.CreateEventInput.Validate.
func parseCreateEventForm(form newEventForm, now time.Time) (events.CreateEventInput, map[string]string) {
	fieldErrors := map[string]string{}
	input := events.CreateEventInput{Title: form.Title}

	if raw := strings.TrimSpace(form.StartsAt); raw != "" {
		if t, err := parseDateTimeLocal(raw); err == nil {
			input.StartsAt = t
		} else {
			fieldErrors["starts_at"] = "Enter a valid date and time."
		}
	}

	if raw := strings.TrimSpace(form.Capacity); raw != "" {
		if n, err := strconv.Atoi(raw); err == nil {
			input.Capacity = n
		} else {
			fieldErrors["capacity"] = "Capacity must be a whole number."
		}
	}

	err := input.Validate(now)
	var verr *events.ValidationError
	if errors.As(err, &verr) {
		for _, f := range verr.Fields {
			if _, exists := fieldErrors[f.Field]; !exists {
				fieldErrors[f.Field] = f.Message
			}
		}
	}

	return input, fieldErrors
}

// parseDateTimeLocal parses the value of an HTML datetime-local input in the
// server's local timezone (see ASSUMPTIONS.md). Browsers usually omit
// seconds, but the seconds form is accepted too.
func parseDateTimeLocal(value string) (time.Time, error) {
	for _, layout := range []string{"2006-01-02T15:04", "2006-01-02T15:04:05"} {
		if t, err := time.ParseInLocation(layout, value, time.Local); err == nil {
			return t, nil
		}
	}
	return time.Time{}, errors.New("invalid datetime-local value")
}

// --------------------------------------------------------- event details ---

type eventPage struct {
	basePage
	Event events.EventDetails
}

func (s *Server) handleEventPage(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	details, err := s.svc.GetEvent(r.Context(), id)
	if errors.Is(err, events.ErrNotFound) {
		s.notFound(w, r, "That event doesn't exist. It may have been mistyped or removed.")
		return
	}
	if err != nil {
		s.internalError(w, r, err)
		return
	}

	s.render(w, r, http.StatusOK, "event.html", eventPage{
		basePage: basePage{Title: details.Title, Now: s.now(), Flash: flashFromQuery(r)},
		Event:    details,
	})
}

// ------------------------------------------------------------- not found ---

type notFoundPage struct {
	basePage
	Message string
}
