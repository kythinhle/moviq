package store_test

import (
	"errors"
	"testing"
	"time"

	"moviq/internal/events"
	"moviq/internal/store"
)

func TestCreateAndListEvents(t *testing.T) {
	svc, pool := newTestEnv(t)
	ctx := testCtx(t)

	soon := mustCreateEvent(t, svc, "  Sooner meetup  ", 5)
	later, err := svc.CreateEvent(ctx, events.CreateEventInput{
		Title:    "Later meetup",
		StartsAt: time.Now().Add(72 * time.Hour),
		Capacity: 3,
	})
	if err != nil {
		t.Fatalf("CreateEvent(later): %v", err)
	}

	past := mustCreateEvent(t, svc, "Old meetup", 1)
	// CreateEvent refuses past dates by design; move this one back in time
	// to exercise the upcoming-first / past-last ordering.
	if _, err := pool.Exec(ctx,
		`UPDATE events SET starts_at = now() - interval '2 days' WHERE id = $1::uuid`, past.ID,
	); err != nil {
		t.Fatalf("move event into the past: %v", err)
	}

	if soon.Title != "Sooner meetup" {
		t.Errorf("title = %q, want trimmed value", soon.Title)
	}
	if soon.ID == "" || later.ID == "" || soon.ID == later.ID {
		t.Fatalf("unexpected ids: %q, %q", soon.ID, later.ID)
	}

	list, err := svc.ListEvents(ctx)
	if err != nil {
		t.Fatalf("ListEvents: %v", err)
	}
	want := []string{soon.ID, later.ID, past.ID}
	if len(list) != len(want) {
		t.Fatalf("got %d events, want %d", len(list), len(want))
	}
	for i, id := range want {
		if list[i].ID != id {
			t.Errorf("event[%d] = %q (%s), want %q", i, list[i].ID, list[i].Title, id)
		}
	}
	if list[0].ConfirmedCount != 0 || list[0].SeatsLeft() != 5 || list[0].IsFull() {
		t.Errorf("fresh event counts wrong: %+v", list[0])
	}
}

func TestMigrateIsIdempotent(t *testing.T) {
	_, pool := newTestEnv(t)
	ctx := testCtx(t)

	// newTestEnv already migrated once; migrating again must be a no-op.
	if err := store.Migrate(ctx, pool); err != nil {
		t.Fatalf("second Migrate: %v", err)
	}

	var versions int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM schema_migrations`).Scan(&versions); err != nil {
		t.Fatalf("count migrations: %v", err)
	}
	if versions != 1 {
		t.Errorf("schema_migrations has %d rows, want 1", versions)
	}
}

func TestCreateEventValidatesAtServiceLevel(t *testing.T) {
	svc, _ := newTestEnv(t)
	ctx := testCtx(t)

	_, err := svc.CreateEvent(ctx, events.CreateEventInput{
		Title:    "   ",
		StartsAt: time.Now().Add(-time.Hour),
		Capacity: 0,
	})
	var verr *events.ValidationError
	if !errors.As(err, &verr) {
		t.Fatalf("CreateEvent error = %v, want *events.ValidationError", err)
	}
	if len(verr.Fields) != 3 {
		t.Fatalf("got %d field errors (%+v), want 3", len(verr.Fields), verr.Fields)
	}
}

func TestNotFoundErrors(t *testing.T) {
	svc, _ := newTestEnv(t)
	ctx := testCtx(t)

	missing := "11111111-1111-1111-1111-111111111111"

	if _, err := svc.GetEvent(ctx, missing); !errors.Is(err, events.ErrNotFound) {
		t.Errorf("GetEvent(missing) = %v, want ErrNotFound", err)
	}
	if _, err := svc.GetEvent(ctx, "not-a-uuid"); !errors.Is(err, events.ErrNotFound) {
		t.Errorf("GetEvent(malformed) = %v, want ErrNotFound", err)
	}
	if _, err := svc.Signup(ctx, missing, events.SignupInput{Name: "Ada", Email: "ada@example.com"}); !errors.Is(err, events.ErrNotFound) {
		t.Errorf("Signup(missing event) = %v, want ErrNotFound", err)
	}
	if _, err := svc.Cancel(ctx, missing); !errors.Is(err, events.ErrNotFound) {
		t.Errorf("Cancel(missing attendee) = %v, want ErrNotFound", err)
	}
	if _, err := svc.Cancel(ctx, "not-a-uuid"); !errors.Is(err, events.ErrNotFound) {
		t.Errorf("Cancel(malformed id) = %v, want ErrNotFound", err)
	}
}
