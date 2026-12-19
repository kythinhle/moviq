package events

import (
	"errors"
	"testing"
	"time"
)

func TestInputsNormalize(t *testing.T) {
	eventIn := CreateEventInput{Title: "  Concurrency night  "}
	eventIn.Normalize()
	if eventIn.Title != "Concurrency night" {
		t.Errorf("event title = %q, want trimmed", eventIn.Title)
	}

	signupIn := SignupInput{Name: "  Ada  ", Email: "  ada@example.com  "}
	signupIn.Normalize()
	if signupIn.Name != "Ada" || signupIn.Email != "ada@example.com" {
		t.Errorf("signup = %+v, want trimmed values", signupIn)
	}
}

func TestValidationErrorHelpers(t *testing.T) {
	verr := &ValidationError{}
	if verr.HasErrors() {
		t.Fatal("fresh ValidationError should not report errors")
	}
	verr.Add("email", "Email is required.")
	verr.Add("name", "Name is required.")
	if !verr.HasErrors() {
		t.Fatal("ValidationError with fields should report errors")
	}
	if got := verr.FieldMessage("email"); got != "Email is required." {
		t.Errorf("FieldMessage(email) = %q", got)
	}
	if got := verr.FieldMessage("name"); got != "Name is required." {
		t.Errorf("FieldMessage(name) = %q", got)
	}
	if got := verr.FieldMessage("missing"); got != "" {
		t.Errorf("FieldMessage(missing) = %q, want empty", got)
	}
}

func TestEventHelpers(t *testing.T) {
	now := time.Date(2027, 1, 1, 12, 0, 0, 0, time.UTC)

	open := Event{Capacity: 5, ConfirmedCount: 2, StartsAt: now.Add(time.Hour)}
	if got := open.SeatsLeft(); got != 3 {
		t.Errorf("SeatsLeft() = %d, want 3", got)
	}
	if open.IsFull() {
		t.Error("IsFull() = true, want false")
	}
	if open.HasStarted(now) {
		t.Error("HasStarted(now) = true, want false")
	}
	if !open.HasStarted(now.Add(time.Hour)) {
		t.Error("HasStarted(start time) = false, want true (start is inclusive)")
	}

	full := Event{Capacity: 3, ConfirmedCount: 3}
	if full.SeatsLeft() != 0 || !full.IsFull() {
		t.Errorf("full event: SeatsLeft=%d IsFull=%v, want 0/true", full.SeatsLeft(), full.IsFull())
	}

	overbooked := Event{Capacity: 3, ConfirmedCount: 5}
	if got := overbooked.SeatsLeft(); got != 0 {
		t.Errorf("overbooked SeatsLeft() = %d, want 0 (never negative)", got)
	}

	confirmed := SignupResult{Attendee: Attendee{Status: StatusConfirmed}}
	if !confirmed.Confirmed() {
		t.Error("SignupResult.Confirmed() = false for confirmed attendee")
	}
	waitlisted := SignupResult{Attendee: Attendee{Status: StatusWaitlisted}, WaitlistPosition: 2}
	if waitlisted.Confirmed() {
		t.Error("SignupResult.Confirmed() = true for waitlisted attendee")
	}

	promotedAt := now
	promoted := Attendee{Status: StatusConfirmed, PromotedAt: &promotedAt}
	if !promoted.IsPromoted() {
		t.Error("IsPromoted() = false when PromotedAt is set")
	}
}

func TestAlreadyCancelledErrorUnwraps(t *testing.T) {
	err := &AlreadyCancelledError{EventID: "evt-1"}
	if !errors.Is(err, ErrAlreadyCancelled) {
		t.Error("errors.Is(AlreadyCancelledError, ErrAlreadyCancelled) = false, want true")
	}
	var target *AlreadyCancelledError
	if !errors.As(error(err), &target) || target.EventID != "evt-1" {
		t.Errorf("errors.As failed or wrong EventID: %+v", target)
	}
}
