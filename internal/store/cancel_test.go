package store_test

import (
	"errors"
	"testing"

	"moviq/internal/events"
)

func TestCancelPromotesFirstWaitlisted(t *testing.T) {
	svc, _ := newTestEnv(t)
	ctx := testCtx(t)
	ev := mustCreateEvent(t, svc, "Promotion", 2)

	a := mustSignup(t, svc, ev.ID, "Ada Lovelace", "ada@example.com")
	b := mustSignup(t, svc, ev.ID, "Grace Hopper", "grace@example.com")
	c := mustSignup(t, svc, ev.ID, "Linus Torvalds", "linus@example.com")
	d := mustSignup(t, svc, ev.ID, "Margaret Hamilton", "margaret@example.com")

	res, err := svc.Cancel(ctx, a.Attendee.ID)
	if err != nil {
		t.Fatalf("Cancel(ada): %v", err)
	}
	if res.EventID != ev.ID {
		t.Errorf("EventID = %q, want %q", res.EventID, ev.ID)
	}
	if res.Cancelled.Status != events.StatusCancelled || res.Cancelled.CancelledAt == nil {
		t.Errorf("cancelled = %+v, want cancelled with cancelled_at set", res.Cancelled)
	}
	if res.Promoted == nil {
		t.Fatal("expected the first waitlisted attendee to be promoted")
	}
	if res.Promoted.ID != c.Attendee.ID || res.Promoted.Status != events.StatusConfirmed || !res.Promoted.IsPromoted() {
		t.Errorf("promoted = %+v, want linus confirmed and marked promoted", *res.Promoted)
	}

	details, err := svc.GetEvent(ctx, ev.ID)
	if err != nil {
		t.Fatalf("GetEvent: %v", err)
	}
	if len(details.Attendees) != 2 || details.Attendees[0].ID != b.Attendee.ID || details.Attendees[1].ID != c.Attendee.ID {
		t.Errorf("attendees = %+v, want [grace, linus]", details.Attendees)
	}
	if !details.Attendees[1].IsPromoted() {
		t.Error("linus should still be marked as promoted on later reads")
	}
	if len(details.Waitlist) != 1 || details.Waitlist[0].ID != d.Attendee.ID || details.Waitlist[0].Position != 1 {
		t.Errorf("waitlist = %+v, want margaret at position 1", details.Waitlist)
	}
	if details.ConfirmedCount != 2 || details.SeatsLeft() != 0 {
		t.Errorf("confirmed=%d seatsLeft=%d, want 2/0", details.ConfirmedCount, details.SeatsLeft())
	}

	// Leaving the waitlist frees no seat and promotes nobody.
	left, err := svc.Cancel(ctx, d.Attendee.ID)
	if err != nil {
		t.Fatalf("Cancel(margaret): %v", err)
	}
	if left.Promoted != nil {
		t.Errorf("leaving the waitlist promoted %+v", *left.Promoted)
	}
	details, _ = svc.GetEvent(ctx, ev.ID)
	if len(details.Waitlist) != 0 || details.ConfirmedCount != 2 {
		t.Errorf("after leaving waitlist: waitlist=%d confirmed=%d, want 0/2", len(details.Waitlist), details.ConfirmedCount)
	}

	// Cancelling a confirmed attendee with nobody waiting just frees the seat.
	last, err := svc.Cancel(ctx, b.Attendee.ID)
	if err != nil {
		t.Fatalf("Cancel(grace): %v", err)
	}
	if last.Promoted != nil {
		t.Errorf("cancel with empty waitlist promoted %+v", *last.Promoted)
	}
	details, _ = svc.GetEvent(ctx, ev.ID)
	if details.SeatsLeft() != 1 || details.ConfirmedCount != 1 || len(details.Attendees) != 1 || details.Attendees[0].ID != c.Attendee.ID {
		t.Errorf("after grace left: seatsLeft=%d confirmed=%d attendees=%+v", details.SeatsLeft(), details.ConfirmedCount, details.Attendees)
	}

	// The next sign-up takes the freed seat directly.
	k := mustSignup(t, svc, ev.ID, "Katherine Johnson", "katherine@example.com")
	if !k.Confirmed() || k.WaitlistPosition != 0 {
		t.Errorf("katherine = %+v, want immediate confirmation", k)
	}
	details, _ = svc.GetEvent(ctx, ev.ID)
	if details.SeatsLeft() != 0 || len(details.Attendees) != 2 {
		t.Errorf("after katherine joined: seatsLeft=%d attendees=%d, want 0/2", details.SeatsLeft(), len(details.Attendees))
	}
}

func TestCancelledEmailCanSignUpAgain(t *testing.T) {
	svc, _ := newTestEnv(t)
	ctx := testCtx(t)
	ev := mustCreateEvent(t, svc, "Rejoin", 1)

	first := mustSignup(t, svc, ev.ID, "Ada", "ada@example.com")
	if _, err := svc.Cancel(ctx, first.Attendee.ID); err != nil {
		t.Fatalf("Cancel: %v", err)
	}

	// The seat is free again, so the same email (any casing) is confirmed.
	again := mustSignup(t, svc, ev.ID, "Ada Again", "ADA@example.com")
	if !again.Confirmed() {
		t.Errorf("re-signup = %+v, want confirmed", again)
	}
	details, _ := svc.GetEvent(ctx, ev.ID)
	if len(details.Attendees) != 1 || details.Attendees[0].ID != again.Attendee.ID {
		t.Errorf("attendees = %+v, want only the new registration", details.Attendees)
	}
}

func TestCancelTwiceReturnsAlreadyCancelledWithEventID(t *testing.T) {
	svc, _ := newTestEnv(t)
	ctx := testCtx(t)
	ev := mustCreateEvent(t, svc, "Double cancel", 1)
	a := mustSignup(t, svc, ev.ID, "Ada", "ada@example.com")

	if _, err := svc.Cancel(ctx, a.Attendee.ID); err != nil {
		t.Fatalf("first Cancel: %v", err)
	}
	_, err := svc.Cancel(ctx, a.Attendee.ID)
	if !errors.Is(err, events.ErrAlreadyCancelled) {
		t.Fatalf("second Cancel error = %v, want ErrAlreadyCancelled", err)
	}
	var ace *events.AlreadyCancelledError
	if !errors.As(err, &ace) || ace.EventID != ev.ID {
		t.Errorf("AlreadyCancelledError = %+v, want EventID %q", ace, ev.ID)
	}
}

func TestSignupClosesOnceEventHasStarted(t *testing.T) {
	svc, pool := newTestEnv(t)
	ctx := testCtx(t)
	ev := mustCreateEvent(t, svc, "Started", 2)
	a := mustSignup(t, svc, ev.ID, "Ada", "ada@example.com")

	if _, err := pool.Exec(ctx,
		`UPDATE events SET starts_at = now() - interval '1 hour' WHERE id = $1::uuid`, ev.ID,
	); err != nil {
		t.Fatalf("move event into the past: %v", err)
	}

	_, err := svc.Signup(ctx, ev.ID, events.SignupInput{Name: "Grace", Email: "grace@example.com"})
	if !errors.Is(err, events.ErrEventStarted) {
		t.Fatalf("signup after start: err = %v, want ErrEventStarted", err)
	}

	// Cancellation stays possible after the event has started.
	if _, err := svc.Cancel(ctx, a.Attendee.ID); err != nil {
		t.Errorf("Cancel after start: %v", err)
	}
}
