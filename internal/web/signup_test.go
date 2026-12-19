package web

import (
	"context"
	"net/http"
	"net/url"
	"testing"

	"moviq/internal/events"
)

func TestSignupConfirmedRedirectsWithFlashAndBanner(t *testing.T) {
	var gotInput events.SignupInput
	h := newTestHandler(t, &fakeService{
		details: sampleDetails(),
		signupFn: func(_ context.Context, eventID string, in events.SignupInput) (events.SignupResult, error) {
			if eventID != testEventID {
				t.Errorf("eventID = %q, want %q", eventID, testEventID)
			}
			gotInput = in
			return events.SignupResult{Attendee: events.Attendee{
				ID: "new-attendee", EventID: eventID,
				Name: in.Name, Email: in.Email, Status: events.StatusConfirmed,
			}}, nil
		},
	})

	rec := doRequest(h, http.MethodPost, "/events/"+testEventID+"/signups", url.Values{
		"name":  {"  Katherine Johnson  "},
		"email": {"  katherine@example.com  "},
	})
	if rec.Code != http.StatusSeeOther {
		t.Fatalf("status = %d, want 303 (body: %s)", rec.Code, rec.Body.String())
	}
	if gotInput.Name != "Katherine Johnson" || gotInput.Email != "katherine@example.com" {
		t.Errorf("service input = %+v, want trimmed values", gotInput)
	}

	loc := rec.Header().Get("Location")
	u, err := url.Parse(loc)
	if err != nil {
		t.Fatalf("parse Location %q: %v", loc, err)
	}
	q := u.Query()
	if u.Path != "/events/"+testEventID {
		t.Errorf("Location path = %q, want event page", u.Path)
	}
	if q.Get("flash") != "confirmed" || q.Get("name") != "Katherine Johnson" || q.Get("pos") != "" {
		t.Errorf("Location query = %v", q)
	}

	// Following the redirect renders the confirmation banner.
	rec = doRequest(h, http.MethodGet, loc, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("follow-up status = %d, want 200", rec.Code)
	}
	assertContains(t, rec.Body.String(), "Katherine Johnson", "seat is confirmed", "flash-success")
}

func TestSignupWaitlistedRedirectsWithPositionAndBanner(t *testing.T) {
	h := newTestHandler(t, &fakeService{
		details: sampleDetails(),
		signupFn: func(_ context.Context, eventID string, in events.SignupInput) (events.SignupResult, error) {
			return events.SignupResult{
				Attendee: events.Attendee{
					ID: "new-attendee", EventID: eventID,
					Name: in.Name, Email: in.Email, Status: events.StatusWaitlisted,
				},
				WaitlistPosition: 2,
			}, nil
		},
	})

	rec := doRequest(h, http.MethodPost, "/events/"+testEventID+"/signups", url.Values{
		"name": {"Linus Torvalds"}, "email": {"linus@example.com"},
	})
	if rec.Code != http.StatusSeeOther {
		t.Fatalf("status = %d, want 303", rec.Code)
	}

	loc := rec.Header().Get("Location")
	u, err := url.Parse(loc)
	if err != nil {
		t.Fatalf("parse Location %q: %v", loc, err)
	}
	q := u.Query()
	if q.Get("flash") != "waitlisted" || q.Get("pos") != "2" || q.Get("name") != "Linus Torvalds" {
		t.Errorf("Location query = %v", q)
	}

	rec = doRequest(h, http.MethodGet, loc, nil)
	assertContains(t, rec.Body.String(), "#2 on the waitlist", "Linus Torvalds", "promoted automatically")
}

func TestSignupValidationErrorsRerender422(t *testing.T) {
	called := false
	h := newTestHandler(t, &fakeService{
		details: sampleDetails(),
		signupFn: func(context.Context, string, events.SignupInput) (events.SignupResult, error) {
			called = true
			return events.SignupResult{}, nil
		},
	})

	rec := doRequest(h, http.MethodPost, "/events/"+testEventID+"/signups", url.Values{
		"name": {""}, "email": {"not-an-email"},
	})
	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("status = %d, want 422", rec.Code)
	}
	if called {
		t.Error("service Signup must not be called for invalid input")
	}
	assertContains(t, rec.Body.String(),
		"Name is required.",
		"Enter a valid email address, like ada@example.com.",
		`value="not-an-email"`,
		`aria-invalid="true"`,
	)
}

func TestSignupAlreadyRegisteredRerenders422(t *testing.T) {
	h := newTestHandler(t, &fakeService{
		details: sampleDetails(),
		signupFn: func(context.Context, string, events.SignupInput) (events.SignupResult, error) {
			return events.SignupResult{}, events.ErrAlreadyRegistered
		},
	})

	rec := doRequest(h, http.MethodPost, "/events/"+testEventID+"/signups", url.Values{
		"name": {"Ada Clone"}, "email": {"ada@example.com"},
	})
	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("status = %d, want 422", rec.Code)
	}
	assertContains(t, rec.Body.String(),
		"already registered for this event",
		`value="Ada Clone"`,
		`value="ada@example.com"`,
	)
}

func TestSignupAfterStartRerenders422(t *testing.T) {
	h := newTestHandler(t, &fakeService{
		details: sampleDetails(),
		signupFn: func(context.Context, string, events.SignupInput) (events.SignupResult, error) {
			return events.SignupResult{}, events.ErrEventStarted
		},
	})
	rec := doRequest(h, http.MethodPost, "/events/"+testEventID+"/signups", url.Values{
		"name": {"Late"}, "email": {"late@example.com"},
	})
	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("status = %d, want 422", rec.Code)
	}
	assertContains(t, rec.Body.String(), "already started", "Late")
}
