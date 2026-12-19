package events

import (
	"errors"
	"strings"
	"testing"
	"time"
)

func TestCreateEventInputValidate(t *testing.T) {
	now := time.Date(2027, 1, 1, 12, 0, 0, 0, time.UTC)
	future := now.Add(24 * time.Hour)

	cases := []struct {
		name       string
		in         CreateEventInput
		wantFields []string // field names expected in this order; nil means valid
	}{
		{"valid", CreateEventInput{Title: "Go meetup", StartsAt: future, Capacity: 10}, nil},
		{"surrounding whitespace in title", CreateEventInput{Title: "  Go meetup  ", StartsAt: future, Capacity: 1}, nil},
		{"title at max length", CreateEventInput{Title: strings.Repeat("x", MaxTitleLen), StartsAt: future, Capacity: 1}, nil},
		{"capacity at max", CreateEventInput{Title: "T", StartsAt: future, Capacity: MaxCapacity}, nil},
		{"missing title", CreateEventInput{Title: "   ", StartsAt: future, Capacity: 1}, []string{"title"}},
		{"title too long", CreateEventInput{Title: strings.Repeat("é", MaxTitleLen+1), StartsAt: future, Capacity: 1}, []string{"title"}},
		{"missing start time", CreateEventInput{Title: "T", Capacity: 1}, []string{"starts_at"}},
		{"start in the past", CreateEventInput{Title: "T", StartsAt: now.Add(-time.Second), Capacity: 1}, []string{"starts_at"}},
		{"start equals now", CreateEventInput{Title: "T", StartsAt: now, Capacity: 1}, []string{"starts_at"}},
		{"capacity zero", CreateEventInput{Title: "T", StartsAt: future, Capacity: 0}, []string{"capacity"}},
		{"capacity negative", CreateEventInput{Title: "T", StartsAt: future, Capacity: -5}, []string{"capacity"}},
		{"capacity too large", CreateEventInput{Title: "T", StartsAt: future, Capacity: MaxCapacity + 1}, []string{"capacity"}},
		{"multiple problems", CreateEventInput{Title: "", Capacity: 0}, []string{"title", "starts_at", "capacity"}},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := tc.in.Validate(now)
			if tc.wantFields == nil {
				if err != nil {
					t.Fatalf("Validate() = %v, want nil", err)
				}
				return
			}

			var verr *ValidationError
			if !errors.As(err, &verr) {
				t.Fatalf("Validate() error = %v, want *ValidationError", err)
			}
			if len(verr.Fields) != len(tc.wantFields) {
				t.Fatalf("got fields %+v, want %v", verr.Fields, tc.wantFields)
			}
			for i, want := range tc.wantFields {
				if verr.Fields[i].Field != want {
					t.Errorf("field[%d] = %q, want %q", i, verr.Fields[i].Field, want)
				}
				if verr.Fields[i].Message == "" {
					t.Errorf("field[%d] (%s) has an empty message", i, want)
				}
			}
		})
	}
}

func TestSignupInputValidate(t *testing.T) {
	cases := []struct {
		name       string
		in         SignupInput
		wantFields []string
	}{
		{"valid", SignupInput{Name: "Ada Lovelace", Email: "ada@example.com"}, nil},
		{"valid uppercase email", SignupInput{Name: "Ada", Email: "ADA@EXAMPLE.COM"}, nil},
		{"valid plus tag and subdomain", SignupInput{Name: "Ada", Email: "ada+events@mail.example.co.uk"}, nil},
		{"name at max length", SignupInput{Name: strings.Repeat("n", MaxNameLen), Email: "ada@example.com"}, nil},
		{"email at max length", SignupInput{Name: "Ada", Email: strings.Repeat("a", MaxEmailLen-len("@example.com")) + "@example.com"}, nil},
		{"missing name", SignupInput{Name: "   ", Email: "ada@example.com"}, []string{"name"}},
		{"name too long", SignupInput{Name: strings.Repeat("n", MaxNameLen+1), Email: "ada@example.com"}, []string{"name"}},
		{"missing email", SignupInput{Name: "Ada", Email: ""}, []string{"email"}},
		{"email without at sign", SignupInput{Name: "Ada", Email: "ada.example.com"}, []string{"email"}},
		{"email without domain dot", SignupInput{Name: "Ada", Email: "ada@example"}, []string{"email"}},
		{"email with spaces", SignupInput{Name: "Ada", Email: "ada lovelace@example.com"}, []string{"email"}},
		{"email too long", SignupInput{Name: "Ada", Email: strings.Repeat("a", MaxEmailLen) + "@example.com"}, []string{"email"}},
		{"both invalid", SignupInput{Name: "", Email: "nope"}, []string{"name", "email"}},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := tc.in.Validate()
			if tc.wantFields == nil {
				if err != nil {
					t.Fatalf("Validate() = %v, want nil", err)
				}
				return
			}

			var verr *ValidationError
			if !errors.As(err, &verr) {
				t.Fatalf("Validate() error = %v, want *ValidationError", err)
			}
			if len(verr.Fields) != len(tc.wantFields) {
				t.Fatalf("got fields %+v, want %v", verr.Fields, tc.wantFields)
			}
			for i, want := range tc.wantFields {
				if verr.Fields[i].Field != want {
					t.Errorf("field[%d] = %q, want %q", i, verr.Fields[i].Field, want)
				}
			}
		})
	}
}

func TestValidID(t *testing.T) {
	valid := []string{
		"ecdf5682-358c-4b76-8994-6292d656df07",
		"ECDF5682-358C-4B76-8994-6292D656DF07",
	}
	for _, id := range valid {
		if !ValidID(id) {
			t.Errorf("ValidID(%q) = false, want true", id)
		}
	}

	invalid := []string{
		"",
		"not-a-uuid",
		"ecdf5682-358c-4b76-8994-6292d656df0",   // too short
		"ecdf5682-358c-4b76-8994-6292d656df077", // too long
		"ecdf5682x358c-4b76-8994-6292d656df07",  // wrong separator
		"gcfd5682-358c-4b76-8994-6292d656df07",  // non-hex character
	}
	for _, id := range invalid {
		if ValidID(id) {
			t.Errorf("ValidID(%q) = true, want false", id)
		}
	}
}
