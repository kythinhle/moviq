// Package events defines the domain model, validation rules and service
// contract for events, sign-ups, the waitlist and cancellation.
package events

import (
	"context"
	"errors"
	"fmt"
	"time"
)

// Status is the lifecycle state of a registration.
type Status string

const (
	// StatusConfirmed means the attendee holds one of the event's seats.
	StatusConfirmed Status = "confirmed"
	// StatusWaitlisted means the event was full and the attendee is queued.
	StatusWaitlisted Status = "waitlisted"
	// StatusCancelled means the attendee gave up their seat or waitlist spot.
	StatusCancelled Status = "cancelled"
)

// Sentinel errors returned by Service implementations so transports can map
// them to user-facing messages without inspecting database errors.
var (
	ErrNotFound          = errors.New("not found")
	ErrAlreadyRegistered = errors.New("this email is already registered for this event")
	ErrEventStarted      = errors.New("this event has already started")
	ErrAlreadyCancelled  = errors.New("this registration is already cancelled")
)

// AlreadyCancelledError is returned by Service.Cancel when the registration
// was already cancelled. It unwraps to ErrAlreadyCancelled and carries the
// event id so callers can still navigate back to the event page.
type AlreadyCancelledError struct {
	EventID string
}

func (e *AlreadyCancelledError) Error() string {
	return fmt.Sprintf("registration is already cancelled (event %s)", e.EventID)
}

// Unwrap lets errors.Is(err, ErrAlreadyCancelled) match.
func (e *AlreadyCancelledError) Unwrap() error { return ErrAlreadyCancelled }

// FieldError describes a single validation problem on one form field.
type FieldError struct {
	Field   string
	Message string
}

// ValidationError collects all field errors found while validating input.
type ValidationError struct {
	Fields []FieldError
}

func (e *ValidationError) Error() string {
	if len(e.Fields) == 0 {
		return "validation failed"
	}
	return fmt.Sprintf("validation failed: %s: %s", e.Fields[0].Field, e.Fields[0].Message)
}

// Add records a validation problem for a field.
func (e *ValidationError) Add(field, message string) {
	e.Fields = append(e.Fields, FieldError{Field: field, Message: message})
}

// HasErrors reports whether any problems were recorded.
func (e *ValidationError) HasErrors() bool { return len(e.Fields) > 0 }

// FieldMessage returns the first message recorded for the given field, or "".
func (e *ValidationError) FieldMessage(field string) string {
	for _, f := range e.Fields {
		if f.Field == field {
			return f.Message
		}
	}
	return ""
}

// Event is a capacity-limited gathering.
type Event struct {
	ID             string
	Title          string
	StartsAt       time.Time
	Capacity       int
	CreatedAt      time.Time
	ConfirmedCount int
}

// SeatsLeft is the number of confirmed seats still available (never negative).
func (e Event) SeatsLeft() int {
	if e.ConfirmedCount >= e.Capacity {
		return 0
	}
	return e.Capacity - e.ConfirmedCount
}

// IsFull reports whether every seat is taken.
func (e Event) IsFull() bool { return e.SeatsLeft() == 0 }

// HasStarted reports whether the event's start time has been reached.
func (e Event) HasStarted(now time.Time) bool { return !now.Before(e.StartsAt) }

// Attendee is one registration for an event.
type Attendee struct {
	ID          string
	EventID     string
	Name        string
	Email       string
	Status      Status
	CreatedAt   time.Time
	PromotedAt  *time.Time
	CancelledAt *time.Time
}

// IsPromoted reports whether the attendee was moved from waitlist to
// confirmed automatically.
func (a Attendee) IsPromoted() bool { return a.PromotedAt != nil }

// WaitlistEntry is a waitlisted attendee together with their 1-based position.
type WaitlistEntry struct {
	Attendee
	Position int
}

// EventDetails is the event page read model: the event itself plus its
// confirmed attendees (in sign-up order) and its waitlist (in FIFO order).
type EventDetails struct {
	Event
	Attendees []Attendee
	Waitlist  []WaitlistEntry
}

// SignupResult is returned by Service.Signup.
type SignupResult struct {
	Attendee Attendee
	// WaitlistPosition is 0 for confirmed attendees and the 1-based position
	// for waitlisted attendees.
	WaitlistPosition int
}

// Confirmed reports whether the sign-up was confirmed immediately.
func (r SignupResult) Confirmed() bool { return r.Attendee.Status == StatusConfirmed }

// CancelResult is returned by Service.Cancel. Promoted is nil when nobody
// was promoted (waitlisted cancellation, waitlist empty, or seat still free).
type CancelResult struct {
	EventID   string
	Cancelled Attendee
	Promoted  *Attendee
}

// Service is the business-logic contract used by the HTTP layer. The
// PostgreSQL implementation lives in internal/store.
type Service interface {
	CreateEvent(ctx context.Context, in CreateEventInput) (Event, error)
	ListEvents(ctx context.Context) ([]Event, error)
	GetEvent(ctx context.Context, id string) (EventDetails, error)
	Signup(ctx context.Context, eventID string, in SignupInput) (SignupResult, error)
	Cancel(ctx context.Context, attendeeID string) (CancelResult, error)
}
