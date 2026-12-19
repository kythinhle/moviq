package web

import (
	"errors"
	"fmt"
	"net/http"
	"net/url"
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
// The optional "name" and "pos" parameters are display-only values written
// by our own redirects; html/template escapes them like any other data.
func flashFromQuery(r *http.Request) *flashMessage {
	q := r.URL.Query()
	name := shortenDisplay(q.Get("name"), events.MaxNameLen)

	switch q.Get("flash") {
	case "event_created":
		return &flashMessage{
			Kind: "success",
			Text: "Event created. Share this page so people can sign up.",
		}
	case "confirmed":
		text := "You're in — your seat is confirmed."
		if name != "" {
			text = fmt.Sprintf("You're in, %s — your seat is confirmed.", name)
		}
		return &flashMessage{Kind: "success", Text: text}
	case "waitlisted":
		text := "The event is full, so you're on the waitlist."
		if name != "" {
			text = fmt.Sprintf("The event is full, so you're on the waitlist, %s.", name)
		}
		detail := "You'll be promoted automatically when a confirmed attendee cancels."
		if pos, err := strconv.Atoi(q.Get("pos")); err == nil && pos > 0 {
			text = fmt.Sprintf("The event is full — you're #%d on the waitlist.", pos)
			if name != "" {
				text = fmt.Sprintf("The event is full — you're #%d on the waitlist, %s.", pos, name)
			}
		}
		return &flashMessage{Kind: "success", Text: text, Detail: detail}
	case "cancelled":
		text := "Registration cancelled."
		if name != "" {
			text = fmt.Sprintf("%s's registration was cancelled.", name)
		}
		detail := ""
		if promoted := shortenDisplay(q.Get("promoted"), events.MaxNameLen); promoted != "" {
			detail = fmt.Sprintf("%s was promoted from the waitlist and is now confirmed.", promoted)
		}
		return &flashMessage{Kind: "success", Text: text, Detail: detail}
	case "already_cancelled":
		return &flashMessage{Kind: "error", Text: "That registration is already cancelled."}
	default:
		return nil
	}
}

// shortenDisplay trims a query parameter used only for on-screen display and
// caps its length so arbitrarily long URLs cannot bloat the page.
func shortenDisplay(v string, maxRunes int) string {
	r := []rune(strings.TrimSpace(v))
	if len(r) > maxRunes {
		return string(r[:maxRunes])
	}
	return string(r)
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

type signupForm struct {
	Name  string
	Email string
}

type eventPage struct {
	basePage
	Event        events.EventDetails
	SignupForm   signupForm
	SignupErrors map[string]string
	SignupError  string
}

func (s *Server) handleEventPage(w http.ResponseWriter, r *http.Request) {
	s.renderEventPage(w, r, http.StatusOK, r.PathValue("id"), s.now(), signupForm{}, nil, "")
}

// renderEventPage loads the event and renders the event page. It is shared
// by the GET handler and by sign-up failures, which must re-render with the
// submitted values and a 422 status.
func (s *Server) renderEventPage(w http.ResponseWriter, r *http.Request, status int, id string, now time.Time, form signupForm, fieldErrors map[string]string, generalError string) {
	details, err := s.svc.GetEvent(r.Context(), id)
	if errors.Is(err, events.ErrNotFound) {
		s.notFound(w, r, "That event doesn't exist. It may have been mistyped or removed.")
		return
	}
	if err != nil {
		s.internalError(w, r, err)
		return
	}
	if fieldErrors == nil {
		fieldErrors = map[string]string{}
	}

	s.render(w, r, status, "event.html", eventPage{
		basePage:     basePage{Title: details.Title, Now: now, Flash: flashFromQuery(r)},
		Event:        details,
		SignupForm:   form,
		SignupErrors: fieldErrors,
		SignupError:  generalError,
	})
}

// --------------------------------------------------------------- sign-up ---

func (s *Server) handleSignup(w http.ResponseWriter, r *http.Request) {
	eventID := r.PathValue("id")
	if err := r.ParseForm(); err != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}

	now := s.now()
	form := signupForm{
		Name:  r.PostFormValue("name"),
		Email: r.PostFormValue("email"),
	}
	input := events.SignupInput{Name: form.Name, Email: form.Email}
	input.Normalize()

	fieldErrors := map[string]string{}
	collectFieldErrors(input.Validate(), fieldErrors)

	if len(fieldErrors) == 0 {
		res, err := s.svc.Signup(r.Context(), eventID, input)
		var verr *events.ValidationError
		switch {
		case err == nil:
			q := url.Values{}
			if res.Confirmed() {
				q.Set("flash", "confirmed")
			} else {
				q.Set("flash", "waitlisted")
				q.Set("pos", strconv.Itoa(res.WaitlistPosition))
			}
			q.Set("name", res.Attendee.Name)
			http.Redirect(w, r, "/events/"+eventID+"?"+q.Encode(), http.StatusSeeOther)
			return
		case errors.Is(err, events.ErrNotFound):
			s.notFound(w, r, "That event doesn't exist. It may have been mistyped or removed.")
			return
		case errors.Is(err, events.ErrEventStarted):
			s.renderEventPage(w, r, http.StatusUnprocessableEntity, eventID, now, form, fieldErrors,
				"This event has already started, so sign-ups are closed.")
			return
		case errors.Is(err, events.ErrAlreadyRegistered):
			s.renderEventPage(w, r, http.StatusUnprocessableEntity, eventID, now, form, fieldErrors,
				"That email is already registered for this event. Cancel the existing registration below if you need to change it.")
			return
		case errors.As(err, &verr):
			collectFieldErrors(err, fieldErrors)
		default:
			s.internalError(w, r, err)
			return
		}
	}

	s.renderEventPage(w, r, http.StatusUnprocessableEntity, eventID, now, form, fieldErrors, "")
}

// collectFieldErrors copies *events.ValidationError messages into dst,
// keeping the first message per field. Non-validation errors are ignored.
func collectFieldErrors(err error, dst map[string]string) {
	var verr *events.ValidationError
	if !errors.As(err, &verr) {
		return
	}
	for _, f := range verr.Fields {
		if _, exists := dst[f.Field]; !exists {
			dst[f.Field] = f.Message
		}
	}
}

// ----------------------------------------------------------------- cancel ---

// handleCancel cancels a registration. Cancelling a confirmed attendee may
// promote the first waitlisted attendee; the redirect carries both names so
// the event page can announce the promotion.
func (s *Server) handleCancel(w http.ResponseWriter, r *http.Request) {
	attendeeID := r.PathValue("id")
	res, err := s.svc.Cancel(r.Context(), attendeeID)
	if err != nil {
		var ace *events.AlreadyCancelledError
		switch {
		case errors.As(err, &ace):
			// Send the user back to the event page they came from.
			http.Redirect(w, r, "/events/"+ace.EventID+"?flash=already_cancelled", http.StatusSeeOther)
		case errors.Is(err, events.ErrNotFound):
			s.notFound(w, r, "That registration doesn't exist. It may have been cancelled already.")
		default:
			s.internalError(w, r, err)
		}
		return
	}

	q := url.Values{}
	q.Set("flash", "cancelled")
	q.Set("name", res.Cancelled.Name)
	if res.Promoted != nil {
		q.Set("promoted", res.Promoted.Name)
	}
	http.Redirect(w, r, "/events/"+res.EventID+"?"+q.Encode(), http.StatusSeeOther)
}

// ------------------------------------------------------------- not found ---

type notFoundPage struct {
	basePage
	Message string
}
