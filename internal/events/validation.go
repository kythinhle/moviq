package events

import (
	"fmt"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"
)

// Validation limits (see ASSUMPTIONS.md).
const (
	MaxTitleLen = 120
	MaxCapacity = 10000
	MaxNameLen  = 100
	MaxEmailLen = 254
)

var (
	uuidPattern  = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)
	emailPattern = regexp.MustCompile(`^[^\s@]+@[^\s@]+\.[^\s@]+$`)
)

// ValidID reports whether id is a syntactically valid UUID. Identifiers come
// from URL path segments and must be checked before they reach PostgreSQL.
func ValidID(id string) bool { return uuidPattern.MatchString(id) }

// CreateEventInput is the data needed to create an event.
type CreateEventInput struct {
	Title    string
	StartsAt time.Time
	Capacity int
}

// Normalize trims user-typed text.
func (in *CreateEventInput) Normalize() {
	in.Title = strings.TrimSpace(in.Title)
}

// Validate checks every rule and returns a *ValidationError listing all
// problems found, or nil when the input is valid. now allows callers (and
// tests) to control what "the future" means.
func (in CreateEventInput) Validate(now time.Time) error {
	verr := &ValidationError{}

	switch n := utf8.RuneCountInString(strings.TrimSpace(in.Title)); {
	case n == 0:
		verr.Add("title", "Title is required.")
	case n > MaxTitleLen:
		verr.Add("title", fmt.Sprintf("Title must be %d characters or fewer.", MaxTitleLen))
	}

	switch {
	case in.StartsAt.IsZero():
		verr.Add("starts_at", "Date and time is required.")
	case !in.StartsAt.After(now):
		verr.Add("starts_at", "Date and time must be in the future.")
	}

	switch {
	case in.Capacity < 1:
		verr.Add("capacity", "Capacity must be at least 1.")
	case in.Capacity > MaxCapacity:
		verr.Add("capacity", fmt.Sprintf("Capacity must be %d or fewer.", MaxCapacity))
	}

	if verr.HasErrors() {
		return verr
	}
	return nil
}

// SignupInput is the data an attendee submits to sign up.
type SignupInput struct {
	Name  string
	Email string
}

// Normalize trims whitespace from the submitted values.
func (in *SignupInput) Normalize() {
	in.Name = strings.TrimSpace(in.Name)
	in.Email = strings.TrimSpace(in.Email)
}

// Validate checks the attendee name and email format.
func (in SignupInput) Validate() error {
	verr := &ValidationError{}

	switch n := utf8.RuneCountInString(strings.TrimSpace(in.Name)); {
	case n == 0:
		verr.Add("name", "Name is required.")
	case n > MaxNameLen:
		verr.Add("name", fmt.Sprintf("Name must be %d characters or fewer.", MaxNameLen))
	}

	email := strings.TrimSpace(in.Email)
	switch {
	case email == "":
		verr.Add("email", "Email is required.")
	case utf8.RuneCountInString(email) > MaxEmailLen:
		verr.Add("email", fmt.Sprintf("Email must be %d characters or fewer.", MaxEmailLen))
	case !emailPattern.MatchString(email):
		verr.Add("email", "Enter a valid email address, like ada@example.com.")
	}

	if verr.HasErrors() {
		return verr
	}
	return nil
}
