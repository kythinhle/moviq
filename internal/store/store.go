// Package store implements the events service on top of PostgreSQL using
// pgx/v5. All multi-step state changes (sign-up, cancellation, promotion)
// run inside a transaction that locks the event row first, so they are
// serialized per event.
package store

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"moviq/internal/events"
)

// Store is the PostgreSQL-backed implementation of events.Service.
type Store struct {
	pool *pgxpool.Pool
}

var _ events.Service = (*Store)(nil)

// New wraps an existing connection pool.
func New(pool *pgxpool.Pool) *Store { return &Store{pool: pool} }

// Ping checks database connectivity (used by /healthz).
func (s *Store) Ping(ctx context.Context) error { return s.pool.Ping(ctx) }

// attendeeColumns is the column list scanned by scanAttendee. UUIDs are cast
// to text so the domain layer stays free of driver-specific UUID types.
const attendeeColumns = `id::text, event_id::text, name, email, status, created_at, promoted_at, cancelled_at`

// rowScanner is satisfied by pgx.Row and pgx.Rows.
type rowScanner interface {
	Scan(dest ...any) error
}

// scanAttendee scans attendeeColumns into an events.Attendee, normalizing all
// timestamps to UTC.
func scanAttendee(row rowScanner) (events.Attendee, error) {
	var (
		a      events.Attendee
		status string
	)
	if err := row.Scan(
		&a.ID, &a.EventID, &a.Name, &a.Email, &status,
		&a.CreatedAt, &a.PromotedAt, &a.CancelledAt,
	); err != nil {
		return events.Attendee{}, err
	}
	a.Status = events.Status(status)
	a.CreatedAt = a.CreatedAt.UTC()
	if a.PromotedAt != nil {
		t := a.PromotedAt.UTC()
		a.PromotedAt = &t
	}
	if a.CancelledAt != nil {
		t := a.CancelledAt.UTC()
		a.CancelledAt = &t
	}
	return a, nil
}

// CreateEvent validates and inserts a new event.
func (s *Store) CreateEvent(ctx context.Context, in events.CreateEventInput) (events.Event, error) {
	in.Normalize()
	if err := in.Validate(time.Now()); err != nil {
		return events.Event{}, err
	}

	var e events.Event
	err := s.pool.QueryRow(ctx, `
		INSERT INTO events (title, starts_at, capacity)
		VALUES ($1, $2, $3)
		RETURNING id::text, title, starts_at, capacity, created_at`,
		in.Title, in.StartsAt, in.Capacity,
	).Scan(&e.ID, &e.Title, &e.StartsAt, &e.Capacity, &e.CreatedAt)
	if err != nil {
		return events.Event{}, fmt.Errorf("create event: %w", err)
	}
	e.StartsAt = e.StartsAt.UTC()
	e.CreatedAt = e.CreatedAt.UTC()
	return e, nil
}

// ListEvents returns all events: upcoming ones first (soonest first), then
// past ones (most recently started first).
func (s *Store) ListEvents(ctx context.Context) ([]events.Event, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT e.id::text, e.title, e.starts_at, e.capacity, e.created_at,
		       (SELECT count(*) FROM attendees a
		         WHERE a.event_id = e.id AND a.status = 'confirmed') AS confirmed_count
		FROM events e
		ORDER BY (e.starts_at < now()) ASC,
		         CASE WHEN e.starts_at >= now() THEN e.starts_at END ASC,
		         e.starts_at DESC,
		         e.created_at DESC`)
	if err != nil {
		return nil, fmt.Errorf("list events: %w", err)
	}
	defer rows.Close()

	list := []events.Event{}
	for rows.Next() {
		var e events.Event
		if err := rows.Scan(&e.ID, &e.Title, &e.StartsAt, &e.Capacity, &e.CreatedAt, &e.ConfirmedCount); err != nil {
			return nil, fmt.Errorf("scan event: %w", err)
		}
		e.StartsAt = e.StartsAt.UTC()
		e.CreatedAt = e.CreatedAt.UTC()
		list = append(list, e)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("list events: %w", err)
	}
	return list, nil
}

// GetEvent loads the event page read model: details, confirmed attendees in
// sign-up order and the waitlist in FIFO order with positions.
func (s *Store) GetEvent(ctx context.Context, id string) (events.EventDetails, error) {
	if !events.ValidID(id) {
		return events.EventDetails{}, events.ErrNotFound
	}

	var d events.EventDetails
	err := s.pool.QueryRow(ctx, `
		SELECT e.id::text, e.title, e.starts_at, e.capacity, e.created_at,
		       (SELECT count(*) FROM attendees a
		         WHERE a.event_id = e.id AND a.status = 'confirmed') AS confirmed_count
		FROM events e
		WHERE e.id = $1::uuid`, id,
	).Scan(&d.ID, &d.Title, &d.StartsAt, &d.Capacity, &d.CreatedAt, &d.ConfirmedCount)
	if errors.Is(err, pgx.ErrNoRows) {
		return events.EventDetails{}, events.ErrNotFound
	}
	if err != nil {
		return events.EventDetails{}, fmt.Errorf("get event: %w", err)
	}
	d.StartsAt = d.StartsAt.UTC()
	d.CreatedAt = d.CreatedAt.UTC()

	confirmed, err := s.listAttendees(ctx, id, events.StatusConfirmed)
	if err != nil {
		return events.EventDetails{}, fmt.Errorf("list confirmed attendees: %w", err)
	}
	waitlisted, err := s.listAttendees(ctx, id, events.StatusWaitlisted)
	if err != nil {
		return events.EventDetails{}, fmt.Errorf("list waitlist: %w", err)
	}

	// Rows are returned in seq order, so a 1-based index is the waitlist
	// position. ConfirmedCount comes from the same query snapshot.
	d.Attendees = confirmed
	d.Waitlist = make([]events.WaitlistEntry, len(waitlisted))
	for i, a := range waitlisted {
		d.Waitlist[i] = events.WaitlistEntry{Attendee: a, Position: i + 1}
	}
	return d, nil
}

// listAttendees returns non-cancelled attendees with the given status for an
// event, ordered by sign-up sequence (FIFO).
func (s *Store) listAttendees(ctx context.Context, eventID string, status events.Status) ([]events.Attendee, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT `+attendeeColumns+`
		FROM attendees
		WHERE event_id = $1::uuid AND status = $2
		ORDER BY seq ASC`, eventID, string(status))
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	list := []events.Attendee{}
	for rows.Next() {
		a, err := scanAttendee(rows)
		if err != nil {
			return nil, err
		}
		list = append(list, a)
	}
	return list, rows.Err()
}
