package store_test

import (
	"errors"
	"testing"

	"moviq/internal/events"
)

func TestSignupConfirmsUntilCapacityThenWaitlists(t *testing.T) {
	svc, _ := newTestEnv(t)
	ctx := testCtx(t)
	ev := mustCreateEvent(t, svc, "Capacity 2", 2)

	ada := mustSignup(t, svc, ev.ID, "Ada Lovelace", "Ada@Example.com")
	grace := mustSignup(t, svc, ev.ID, "Grace Hopper", "grace@example.com")
	linus := mustSignup(t, svc, ev.ID, "Linus Torvalds", "linus@example.com")
	margaret := mustSignup(t, svc, ev.ID, "Margaret Hamilton", "margaret@example.com")

	if ada.Attendee.Status != events.StatusConfirmed || !ada.Confirmed() || ada.WaitlistPosition != 0 {
		t.Errorf("ada = %+v, want confirmed with no waitlist position", ada)
	}
	if grace.Attendee.Status != events.StatusConfirmed || !grace.Confirmed() {
		t.Errorf("grace = %+v, want confirmed", grace)
	}
	if ada.Attendee.Email != "Ada@Example.com" {
		t.Errorf("email casing not preserved: %q", ada.Attendee.Email)
	}
	if linus.Attendee.Status != events.StatusWaitlisted || linus.Confirmed() || linus.WaitlistPosition != 1 {
		t.Errorf("linus = %+v, want waitlisted at position 1", linus)
	}
	if margaret.Attendee.Status != events.StatusWaitlisted || margaret.WaitlistPosition != 2 {
		t.Errorf("margaret = %+v, want waitlisted at position 2", margaret)
	}

	details, err := svc.GetEvent(ctx, ev.ID)
	if err != nil {
		t.Fatalf("GetEvent: %v", err)
	}
	if details.ConfirmedCount != 2 || details.SeatsLeft() != 0 || !details.IsFull() {
		t.Errorf("event counts: confirmed=%d seatsLeft=%d full=%v", details.ConfirmedCount, details.SeatsLeft(), details.IsFull())
	}
	if len(details.Attendees) != 2 {
		t.Fatalf("got %d confirmed attendees, want 2", len(details.Attendees))
	}
	if details.Attendees[0].ID != ada.Attendee.ID || details.Attendees[1].ID != grace.Attendee.ID {
		t.Errorf("attendees not in sign-up order: %+v", details.Attendees)
	}
	if len(details.Waitlist) != 2 {
		t.Fatalf("got %d waitlist entries, want 2", len(details.Waitlist))
	}
	if details.Waitlist[0].ID != linus.Attendee.ID || details.Waitlist[0].Position != 1 {
		t.Errorf("waitlist[0] = %+v, want linus at position 1", details.Waitlist[0])
	}
	if details.Waitlist[1].ID != margaret.Attendee.ID || details.Waitlist[1].Position != 2 {
		t.Errorf("waitlist[1] = %+v, want margaret at position 2", details.Waitlist[1])
	}
}

func TestSignupRejectsDuplicateActiveEmail(t *testing.T) {
	svc, _ := newTestEnv(t)
	ctx := testCtx(t)

	full := mustCreateEvent(t, svc, "Capacity 1", 1)
	mustSignup(t, svc, full.ID, "Ada", "ada@example.com")
	waitlisted := mustSignup(t, svc, full.ID, "Bob", "bob@example.com")
	if waitlisted.Confirmed() {
		t.Fatal("expected second signup to be waitlisted")
	}

	for _, email := range []string{"ada@example.com", "ADA@EXAMPLE.COM", "  Ada@Example.com  ", "bob@example.com"} {
		_, err := svc.Signup(ctx, full.ID, events.SignupInput{Name: "Clone", Email: email})
		if !errors.Is(err, events.ErrAlreadyRegistered) {
			t.Errorf("signup with %q: err = %v, want ErrAlreadyRegistered", email, err)
		}
	}
}

func TestSignupValidatesInputBeforeTouchingTheEvent(t *testing.T) {
	svc, _ := newTestEnv(t)
	ctx := testCtx(t)

	_, err := svc.Signup(ctx, "not-a-uuid", events.SignupInput{Name: "   ", Email: "nope"})
	var verr *events.ValidationError
	if !errors.As(err, &verr) {
		t.Fatalf("Signup error = %v, want *events.ValidationError", err)
	}
	if verr.FieldMessage("name") == "" || verr.FieldMessage("email") == "" {
		t.Errorf("expected name and email errors, got %+v", verr.Fields)
	}
}
