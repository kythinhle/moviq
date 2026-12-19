package web

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"moviq/internal/events"
)

const (
	testEventID    = "11111111-1111-4111-8111-111111111111"
	testAttendeeID = "22222222-2222-4222-8222-222222222222"
	testWaitlistID = "33333333-3333-4333-8333-333333333333"
)

var fixedNow = time.Date(2027, 1, 1, 12, 0, 0, 0, time.UTC)

// fakeService is an in-memory events.Service for handler tests: no database
// needed, with function fields for behaviour that varies per test.
type fakeService struct {
	events     []events.Event
	details    events.EventDetails
	detailsErr error
	createFn   func(ctx context.Context, in events.CreateEventInput) (events.Event, error)
	signupFn   func(ctx context.Context, eventID string, in events.SignupInput) (events.SignupResult, error)
	cancelFn   func(ctx context.Context, attendeeID string) (events.CancelResult, error)
}

func (f *fakeService) CreateEvent(ctx context.Context, in events.CreateEventInput) (events.Event, error) {
	if f.createFn != nil {
		return f.createFn(ctx, in)
	}
	return events.Event{}, errors.New("unexpected CreateEvent call")
}

func (f *fakeService) ListEvents(context.Context) ([]events.Event, error) { return f.events, nil }

func (f *fakeService) GetEvent(context.Context, string) (events.EventDetails, error) {
	if f.detailsErr != nil {
		return events.EventDetails{}, f.detailsErr
	}
	return f.details, nil
}

func (f *fakeService) Signup(ctx context.Context, eventID string, in events.SignupInput) (events.SignupResult, error) {
	if f.signupFn != nil {
		return f.signupFn(ctx, eventID, in)
	}
	return events.SignupResult{}, errors.New("unexpected Signup call")
}

func (f *fakeService) Cancel(ctx context.Context, attendeeID string) (events.CancelResult, error) {
	if f.cancelFn != nil {
		return f.cancelFn(ctx, attendeeID)
	}
	return events.CancelResult{}, errors.New("unexpected Cancel call")
}

func newTestHandler(t *testing.T, svc events.Service) http.Handler {
	t.Helper()
	s, err := New(svc, nil)
	if err != nil {
		t.Fatalf("web.New: %v", err)
	}
	s.now = func() time.Time { return fixedNow }
	return s.Handler()
}

// sampleDetails is an upcoming event (capacity 2) with one confirmed
// attendee and one waitlisted attendee.
func sampleDetails() events.EventDetails {
	return events.EventDetails{
		Event: events.Event{
			ID:             testEventID,
			Title:          "Concurrency night",
			StartsAt:       fixedNow.Add(48 * time.Hour),
			Capacity:       2,
			ConfirmedCount: 1,
			CreatedAt:      fixedNow,
		},
		Attendees: []events.Attendee{{
			ID: testAttendeeID, EventID: testEventID,
			Name: "Ada Lovelace", Email: "ada@example.com",
			Status: events.StatusConfirmed, CreatedAt: fixedNow,
		}},
		Waitlist: []events.WaitlistEntry{{
			Attendee: events.Attendee{
				ID: testWaitlistID, EventID: testEventID,
				Name: "Grace Hopper", Email: "grace@example.com",
				Status: events.StatusWaitlisted, CreatedAt: fixedNow,
			},
			Position: 1,
		}},
	}
}

func doRequest(h http.Handler, method, target string, form url.Values) *httptest.ResponseRecorder {
	var body string
	if form != nil {
		body = form.Encode()
	}
	req := httptest.NewRequest(method, target, strings.NewReader(body))
	if form != nil {
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func assertContains(t *testing.T, body string, wants ...string) {
	t.Helper()
	for _, want := range wants {
		if !strings.Contains(body, want) {
			t.Errorf("response body missing %q", want)
		}
	}
}

func TestEventPageRendersDetailsListsAndForms(t *testing.T) {
	h := newTestHandler(t, &fakeService{details: sampleDetails()})
	rec := doRequest(h, http.MethodGet, "/events/"+testEventID, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200 (body: %s)", rec.Code, rec.Body.String())
	}
	assertContains(t, rec.Body.String(),
		"Concurrency night",
		"1 seat left",
		"Ada Lovelace",
		"ada@example.com",
		"Grace Hopper",
		"grace@example.com",
		`title="Waitlist position">#1</span>`,
		`action="/events/`+testEventID+`/signups"`,
		`action="/attendees/`+testAttendeeID+`/cancel"`,
		`action="/attendees/`+testWaitlistID+`/cancel"`,
	)
}

func TestEventPageUnknownEventReturns404(t *testing.T) {
	h := newTestHandler(t, &fakeService{detailsErr: events.ErrNotFound})
	rec := doRequest(h, http.MethodGet, "/events/"+testEventID, nil)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("status = %d, want 404", rec.Code)
	}
	assertContains(t, rec.Body.String(), "Page not found")
}

func TestCreateEventValidationErrorsRerenderForm(t *testing.T) {
	called := false
	h := newTestHandler(t, &fakeService{createFn: func(context.Context, events.CreateEventInput) (events.Event, error) {
		called = true
		return events.Event{}, nil
	}})

	rec := doRequest(h, http.MethodPost, "/events", url.Values{
		"title":     {""},
		"starts_at": {"not-a-date"},
		"capacity":  {"abc"},
	})
	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("status = %d, want 422", rec.Code)
	}
	if called {
		t.Error("service CreateEvent must not be called when the form is invalid")
	}
	assertContains(t, rec.Body.String(),
		"Title is required.",
		"Enter a valid date and time.",
		"Capacity must be a whole number.",
		`value="not-a-date"`,
		`value="abc"`,
	)
}

func TestCreateEventSuccessRedirectsToEventPage(t *testing.T) {
	var got events.CreateEventInput
	h := newTestHandler(t, &fakeService{createFn: func(_ context.Context, in events.CreateEventInput) (events.Event, error) {
		got = in
		return events.Event{ID: testEventID, Title: in.Title}, nil
	}})

	rec := doRequest(h, http.MethodPost, "/events", url.Values{
		"title":     {"  Go meetup  "},
		"starts_at": {"2027-01-15T18:30"},
		"capacity":  {"10"},
	})
	if rec.Code != http.StatusSeeOther {
		t.Fatalf("status = %d, want 303 (body: %s)", rec.Code, rec.Body.String())
	}
	if loc := rec.Header().Get("Location"); loc != "/events/"+testEventID+"?flash=event_created" {
		t.Errorf("Location = %q, want event page with event_created flash", loc)
	}
	if got.Title != "  Go meetup  " || got.Capacity != 10 {
		t.Errorf("service input = %+v", got)
	}
	wantStart := time.Date(2027, 1, 15, 18, 30, 0, 0, time.Local)
	if !got.StartsAt.Equal(wantStart) {
		t.Errorf("StartsAt = %v, want %v (parsed in server local time)", got.StartsAt, wantStart)
	}
}
