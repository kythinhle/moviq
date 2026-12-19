package store

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"moviq/internal/events"
)

// pgUniqueViolation is PostgreSQL's SQLSTATE for unique_violation. Signup
// surfaces it as events.ErrAlreadyRegistered in case the partial unique index
// fires despite the application-level check.
const pgUniqueViolation = "23505"

// Signup registers an attendee for an event. If a seat is free the
// registration is confirmed immediately; otherwise the attendee is appended
// to the FIFO waitlist and the returned result carries their 1-based
// position.
//
// The event row is locked FOR UPDATE for the whole transaction, which
// serializes sign-ups and cancellations per event: the seat count cannot be
// overbooked by concurrent requests.
func (s *Store) Signup(ctx context.Context, eventID string, in events.SignupInput) (events.SignupResult, error) {
	in.Normalize()
	if err := in.Validate(); err != nil {
		return events.SignupResult{}, err
	}
	if !events.ValidID(eventID) {
		return events.SignupResult{}, events.ErrNotFound
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return events.SignupResult{}, fmt.Errorf("begin signup: %w", err)
	}
	// Rollback after a successful commit is a no-op; this only runs on
	// early returns.
	defer func() { _ = tx.Rollback(ctx) }()

	var (
		capacity int
		startsAt time.Time
	)
	err = tx.QueryRow(ctx,
		`SELECT capacity, starts_at FROM events WHERE id = $1::uuid FOR UPDATE`, eventID,
	).Scan(&capacity, &startsAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return events.SignupResult{}, events.ErrNotFound
	}
	if err != nil {
		return events.SignupResult{}, fmt.Errorf("lock event: %w", err)
	}
	if !time.Now().Before(startsAt) {
		return events.SignupResult{}, events.ErrEventStarted
	}

	var confirmed int
	if err := tx.QueryRow(ctx,
		`SELECT count(*) FROM attendees WHERE event_id = $1::uuid AND status = 'confirmed'`, eventID,
	).Scan(&confirmed); err != nil {
		return events.SignupResult{}, fmt.Errorf("count confirmed: %w", err)
	}

	var active int
	if err := tx.QueryRow(ctx, `
		SELECT count(*) FROM attendees
		WHERE event_id = $1::uuid
		  AND lower(email) = lower($2)
		  AND status IN ('confirmed', 'waitlisted')`, eventID, in.Email,
	).Scan(&active); err != nil {
		return events.SignupResult{}, fmt.Errorf("check duplicate email: %w", err)
	}
	if active > 0 {
		return events.SignupResult{}, events.ErrAlreadyRegistered
	}

	status := events.StatusConfirmed
	if confirmed >= capacity {
		status = events.StatusWaitlisted
	}

	a, err := scanAttendee(tx.QueryRow(ctx, `
		INSERT INTO attendees (event_id, name, email, status)
		VALUES ($1::uuid, $2, $3, $4)
		RETURNING `+attendeeColumns,
		eventID, in.Name, in.Email, string(status),
	))
	if err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == pgUniqueViolation {
			return events.SignupResult{}, events.ErrAlreadyRegistered
		}
		return events.SignupResult{}, fmt.Errorf("insert attendee: %w", err)
	}

	res := events.SignupResult{Attendee: a}
	if a.Status == events.StatusWaitlisted {
		// Position = how many waitlisted registrations exist up to and
		// including this one. seq is monotonic, so this is exact.
		if err := tx.QueryRow(ctx, `
			SELECT count(*) FROM attendees w
			WHERE w.event_id = $1::uuid
			  AND w.status = 'waitlisted'
			  AND w.seq <= (SELECT cur.seq FROM attendees cur WHERE cur.id = $2::uuid)`,
			eventID, a.ID,
		).Scan(&res.WaitlistPosition); err != nil {
			return events.SignupResult{}, fmt.Errorf("waitlist position: %w", err)
		}
	}

	if err := tx.Commit(ctx); err != nil {
		return events.SignupResult{}, fmt.Errorf("commit signup: %w", err)
	}
	return res, nil
}
