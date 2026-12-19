package store

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"

	"moviq/internal/events"
)

// Cancel cancels an attendee's registration. When a confirmed attendee
// cancels and a seat becomes free, the first waitlisted attendee (lowest
// seq) is promoted to confirmed inside the same transaction.
//
// Locks are always taken in the same order as Signup (event row first) to
// avoid deadlocks and to serialize seat counting/promotion per event.
func (s *Store) Cancel(ctx context.Context, attendeeID string) (events.CancelResult, error) {
	if !events.ValidID(attendeeID) {
		return events.CancelResult{}, events.ErrNotFound
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return events.CancelResult{}, fmt.Errorf("begin cancel: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	// Locate the event without locking the attendee yet.
	var eventID string
	err = tx.QueryRow(ctx,
		`SELECT event_id::text FROM attendees WHERE id = $1::uuid`, attendeeID,
	).Scan(&eventID)
	if errors.Is(err, pgx.ErrNoRows) {
		return events.CancelResult{}, events.ErrNotFound
	}
	if err != nil {
		return events.CancelResult{}, fmt.Errorf("find attendee event: %w", err)
	}

	// Lock the event row first: this is the serialization point shared with
	// Signup and with concurrent cancellations on the same event.
	var capacity int
	if err := tx.QueryRow(ctx,
		`SELECT capacity FROM events WHERE id = $1::uuid FOR UPDATE`, eventID,
	).Scan(&capacity); err != nil {
		return events.CancelResult{}, fmt.Errorf("lock event: %w", err)
	}

	current, err := scanAttendee(tx.QueryRow(ctx,
		`SELECT `+attendeeColumns+` FROM attendees WHERE id = $1::uuid FOR UPDATE`, attendeeID,
	))
	if errors.Is(err, pgx.ErrNoRows) {
		return events.CancelResult{}, events.ErrNotFound
	}
	if err != nil {
		return events.CancelResult{}, fmt.Errorf("lock attendee: %w", err)
	}
	if current.Status == events.StatusCancelled {
		return events.CancelResult{}, &events.AlreadyCancelledError{EventID: eventID}
	}

	wasConfirmed := current.Status == events.StatusConfirmed

	cancelled, err := scanAttendee(tx.QueryRow(ctx, `
		UPDATE attendees
		SET status = 'cancelled', cancelled_at = now()
		WHERE id = $1::uuid
		RETURNING `+attendeeColumns, attendeeID,
	))
	if err != nil {
		return events.CancelResult{}, fmt.Errorf("cancel attendee: %w", err)
	}

	var promoted *events.Attendee
	if wasConfirmed {
		var confirmed int
		if err := tx.QueryRow(ctx,
			`SELECT count(*) FROM attendees WHERE event_id = $1::uuid AND status = 'confirmed'`, eventID,
		).Scan(&confirmed); err != nil {
			return events.CancelResult{}, fmt.Errorf("count confirmed: %w", err)
		}

		if confirmed < capacity {
			next, err := scanAttendee(tx.QueryRow(ctx, `
				SELECT `+attendeeColumns+`
				FROM attendees
				WHERE event_id = $1::uuid AND status = 'waitlisted'
				ORDER BY seq ASC
				LIMIT 1
				FOR UPDATE`, eventID,
			))
			switch {
			case errors.Is(err, pgx.ErrNoRows):
				// Nobody is waiting; the freed seat stays open.
			case err != nil:
				return events.CancelResult{}, fmt.Errorf("lock first waitlisted: %w", err)
			default:
				updated, err := scanAttendee(tx.QueryRow(ctx, `
					UPDATE attendees
					SET status = 'confirmed', promoted_at = now()
					WHERE id = $1::uuid
					RETURNING `+attendeeColumns, next.ID,
				))
				if err != nil {
					return events.CancelResult{}, fmt.Errorf("promote %s: %w", next.ID, err)
				}
				promoted = &updated
			}
		}
	}

	if err := tx.Commit(ctx); err != nil {
		return events.CancelResult{}, fmt.Errorf("commit cancel: %w", err)
	}
	return events.CancelResult{EventID: eventID, Cancelled: cancelled, Promoted: promoted}, nil
}
