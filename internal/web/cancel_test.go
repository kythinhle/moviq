package web

import (
	"context"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"moviq/internal/events"
)

func TestCancelRedirectsAnnouncingPromotion(t *testing.T) {
	promoted := events.Attendee{
		ID: testWaitlistID, EventID: testEventID,
		Name: "Grace Hopper", Email: "grace@example.com", Status: events.StatusConfirmed,
	}
	h := newTestHandler(t, &fakeService{
		details: sampleDetails(),
		cancelFn: func(_ context.Context, attendeeID string) (events.CancelResult, error) {
			if attendeeID != testAttendeeID {
				t.Errorf("attendeeID = %q, want %q", attendeeID, testAttendeeID)
			}
			return events.CancelResult{
				EventID:   testEventID,
				Cancelled: events.Attendee{ID: testAttendeeID, Name: "Ada Lovelace", Status: events.StatusCancelled},
				Promoted:  &promoted,
			}, nil
		},
	})

	rec := doRequest(h, http.MethodPost, "/attendees/"+testAttendeeID+"/cancel", nil)
	if rec.Code != http.StatusSeeOther {
		t.Fatalf("status = %d, want 303", rec.Code)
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
	if q.Get("flash") != "cancelled" || q.Get("name") != "Ada Lovelace" || q.Get("promoted") != "Grace Hopper" {
		t.Errorf("Location query = %v", q)
	}

	rec = doRequest(h, http.MethodGet, loc, nil)
	assertContains(t, rec.Body.String(),
		"registration was cancelled",
		"Grace Hopper was promoted from the waitlist and is now confirmed.",
	)
}

func TestCancelWithoutPromotionOmitsPromotedParam(t *testing.T) {
	h := newTestHandler(t, &fakeService{
		details: sampleDetails(),
		cancelFn: func(context.Context, string) (events.CancelResult, error) {
			return events.CancelResult{
				EventID:   testEventID,
				Cancelled: events.Attendee{ID: testWaitlistID, Name: "Grace Hopper", Status: events.StatusCancelled},
			}, nil
		},
	})

	rec := doRequest(h, http.MethodPost, "/attendees/"+testWaitlistID+"/cancel", nil)
	if rec.Code != http.StatusSeeOther {
		t.Fatalf("status = %d, want 303", rec.Code)
	}
	loc := rec.Header().Get("Location")
	u, err := url.Parse(loc)
	if err != nil {
		t.Fatalf("parse Location %q: %v", loc, err)
	}
	q := u.Query()
	if q.Get("flash") != "cancelled" || q.Get("promoted") != "" {
		t.Errorf("Location query = %v, want cancelled flash without promoted", q)
	}

	rec = doRequest(h, http.MethodGet, loc, nil)
	body := rec.Body.String()
	assertContains(t, body, "registration was cancelled")
	if strings.Contains(body, "was promoted from the waitlist") {
		t.Error("page must not announce a promotion when nobody was promoted")
	}
}

func TestCancelAlreadyCancelledRedirectsBackToEvent(t *testing.T) {
	h := newTestHandler(t, &fakeService{
		details: sampleDetails(),
		cancelFn: func(context.Context, string) (events.CancelResult, error) {
			return events.CancelResult{}, &events.AlreadyCancelledError{EventID: testEventID}
		},
	})

	rec := doRequest(h, http.MethodPost, "/attendees/"+testAttendeeID+"/cancel", nil)
	if rec.Code != http.StatusSeeOther {
		t.Fatalf("status = %d, want 303", rec.Code)
	}
	loc := rec.Header().Get("Location")
	if loc != "/events/"+testEventID+"?flash=already_cancelled" {
		t.Errorf("Location = %q, want event page with already_cancelled flash", loc)
	}

	rec = doRequest(h, http.MethodGet, loc, nil)
	assertContains(t, rec.Body.String(), "already cancelled", "flash-error")
}

func TestCancelUnknownAttendeeReturns404(t *testing.T) {
	h := newTestHandler(t, &fakeService{
		cancelFn: func(context.Context, string) (events.CancelResult, error) {
			return events.CancelResult{}, events.ErrNotFound
		},
	})
	rec := doRequest(h, http.MethodPost, "/attendees/"+testAttendeeID+"/cancel", nil)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("status = %d, want 404", rec.Code)
	}
	assertContains(t, rec.Body.String(), "Page not found")
}
