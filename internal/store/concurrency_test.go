package store_test

import (
	"fmt"
	"sync"
	"testing"

	"moviq/internal/events"
)

// TestConcurrentSignupsNeverOverbook fires many simultaneous sign-ups at a
// small event. The per-event row lock must guarantee exactly `capacity`
// confirmations, unique sequential waitlist positions, and no errors.
func TestConcurrentSignupsNeverOverbook(t *testing.T) {
	svc, _ := newTestEnv(t)
	ctx := testCtx(t)
	ev := mustCreateEvent(t, svc, "Race for seats", 3)

	const (
		guests   = 24
		capacity = 3
	)
	results := make(chan events.SignupResult, guests)
	errs := make(chan error, guests)

	var wg sync.WaitGroup
	for i := 0; i < guests; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			res, err := svc.Signup(ctx, ev.ID, events.SignupInput{
				Name:  fmt.Sprintf("Guest %d", i),
				Email: fmt.Sprintf("guest%d@example.com", i),
			})
			if err != nil {
				errs <- err
				return
			}
			results <- res
		}(i)
	}
	wg.Wait()
	close(results)
	close(errs)

	for err := range errs {
		t.Fatalf("concurrent signup failed: %v", err)
	}

	confirmed := 0
	positions := map[int]string{}
	for res := range results {
		if res.Confirmed() {
			confirmed++
			if res.WaitlistPosition != 0 {
				t.Errorf("%s confirmed but has waitlist position %d", res.Attendee.Email, res.WaitlistPosition)
			}
			continue
		}
		if res.WaitlistPosition < 1 {
			t.Errorf("%s waitlisted with invalid position %d", res.Attendee.Email, res.WaitlistPosition)
		}
		if prev, dup := positions[res.WaitlistPosition]; dup {
			t.Errorf("position %d assigned to both %s and %s", res.WaitlistPosition, prev, res.Attendee.Email)
		}
		positions[res.WaitlistPosition] = res.Attendee.Email
	}

	if confirmed != capacity {
		t.Fatalf("confirmed = %d, want exactly %d", confirmed, capacity)
	}
	if len(positions) != guests-capacity {
		t.Fatalf("waitlisted = %d, want %d", len(positions), guests-capacity)
	}
	for p := 1; p <= guests-capacity; p++ {
		if _, ok := positions[p]; !ok {
			t.Errorf("waitlist position %d was never assigned", p)
		}
	}

	details, err := svc.GetEvent(ctx, ev.ID)
	if err != nil {
		t.Fatalf("GetEvent: %v", err)
	}
	if details.ConfirmedCount != capacity || len(details.Attendees) != capacity ||
		len(details.Waitlist) != guests-capacity || details.SeatsLeft() != 0 {
		t.Errorf("final state: confirmed=%d attendees=%d waitlist=%d seatsLeft=%d",
			details.ConfirmedCount, len(details.Attendees), len(details.Waitlist), details.SeatsLeft())
	}
}

// TestConcurrentCancellationsPromoteEachWaitlistedOnce cancels both
// confirmed attendees at the same time. Both waitlisted attendees must be
// promoted, each exactly once, and the event must stay full.
func TestConcurrentCancellationsPromoteEachWaitlistedOnce(t *testing.T) {
	svc, _ := newTestEnv(t)
	ctx := testCtx(t)
	ev := mustCreateEvent(t, svc, "Cancellation race", 2)

	a := mustSignup(t, svc, ev.ID, "Ada", "ada@example.com")
	b := mustSignup(t, svc, ev.ID, "Grace", "grace@example.com")
	c := mustSignup(t, svc, ev.ID, "Linus", "linus@example.com")
	d := mustSignup(t, svc, ev.ID, "Margaret", "margaret@example.com")

	var wg sync.WaitGroup
	start := make(chan struct{})
	results := make(chan events.CancelResult, 2)
	errs := make(chan error, 2)

	for _, id := range []string{a.Attendee.ID, b.Attendee.ID} {
		wg.Add(1)
		go func(id string) {
			defer wg.Done()
			<-start
			res, err := svc.Cancel(ctx, id)
			if err != nil {
				errs <- err
				return
			}
			results <- res
		}(id)
	}
	close(start)
	wg.Wait()
	close(results)
	close(errs)

	for err := range errs {
		t.Fatalf("concurrent cancel failed: %v", err)
	}

	promotions := map[string]int{}
	for res := range results {
		if res.Promoted != nil {
			promotions[res.Promoted.ID]++
			if !res.Promoted.IsPromoted() {
				t.Errorf("promoted attendee %s is missing promoted_at", res.Promoted.Name)
			}
		}
	}
	if len(promotions) != 2 || promotions[c.Attendee.ID] != 1 || promotions[d.Attendee.ID] != 1 {
		t.Fatalf("promotions = %v, want linus and margaret promoted exactly once each", promotions)
	}

	details, err := svc.GetEvent(ctx, ev.ID)
	if err != nil {
		t.Fatalf("GetEvent: %v", err)
	}
	if details.ConfirmedCount != 2 || len(details.Attendees) != 2 || len(details.Waitlist) != 0 || details.SeatsLeft() != 0 {
		t.Errorf("final state: confirmed=%d attendees=%d waitlist=%d seatsLeft=%d, want 2/2/0/0",
			details.ConfirmedCount, len(details.Attendees), len(details.Waitlist), details.SeatsLeft())
	}
	confirmedIDs := map[string]bool{}
	for _, att := range details.Attendees {
		confirmedIDs[att.ID] = true
	}
	if !confirmedIDs[c.Attendee.ID] || !confirmedIDs[d.Attendee.ID] {
		t.Errorf("confirmed set = %v, want linus and margaret", confirmedIDs)
	}
}
