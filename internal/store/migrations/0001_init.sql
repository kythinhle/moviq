-- Initial schema for MOVIQ Events.
--
-- events: one row per event; capacity is a positive integer fixed at creation.
-- attendees: one row per registration. Rows are never physically deleted;
--   cancellations flip status to 'cancelled' so the history is kept.
-- seq is a globally monotonic insertion sequence used to keep the waitlist
--   strictly first-come, first-served (FIFO) independent of timestamp ties.

CREATE TABLE events (
    id         UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    title      TEXT NOT NULL,
    starts_at  TIMESTAMPTZ NOT NULL,
    capacity   INTEGER NOT NULL CHECK (capacity > 0),
    created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE TABLE attendees (
    id           UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    event_id     UUID NOT NULL REFERENCES events (id) ON DELETE CASCADE,
    seq          BIGSERIAL NOT NULL,
    name         TEXT NOT NULL,
    email        TEXT NOT NULL,
    status       TEXT NOT NULL CHECK (status IN ('confirmed', 'waitlisted', 'cancelled')),
    created_at   TIMESTAMPTZ NOT NULL DEFAULT now(),
    promoted_at  TIMESTAMPTZ,
    cancelled_at TIMESTAMPTZ
);

-- At most one active (confirmed or waitlisted) registration per email and
-- event, compared case-insensitively. Cancelled rows are exempt so somebody
-- who cancelled may sign up again later.
CREATE UNIQUE INDEX attendees_active_email_per_event_idx
    ON attendees (event_id, lower(email))
    WHERE status IN ('confirmed', 'waitlisted');

-- Serves seat counts, waitlist ordering and event page listings.
CREATE INDEX attendees_event_status_seq_idx
    ON attendees (event_id, status, seq);

-- Serves the upcoming/past ordering on the events index page.
CREATE INDEX events_starts_at_idx
    ON events (starts_at);
