# Assumptions & Design Decisions

The brief deliberately leaves some details open. This file records every
assumption made while building MOVIQ Events, together with the reasoning.

## Scope & roles

1. **No authentication in this sample.** "Organizer" and "attendee" are
   unauthenticated roles: anyone who visits `/events/new` can create an event,
   and anyone can sign up with a name and email. Authentication/authorization
   is intentionally out of scope for a small sample app.
2. **No attendee accounts.** An attendee is identified by the email they type
   at sign-up. There is no login and no attendee dashboard.
3. **Cancellation uses an unguessable token.** Each registration gets a UUID
   attendee ID that acts as a capability token. The event page exposes
   "Cancel" buttons for every listed registration, and the URL
   `POST /attendees/{id}/cancel` is the canonical way to cancel. In a
   production app this would be behind a per-attendee signed link sent by
   email and/or organizer login; for the sample it keeps the flow one click.

## Events

4. **Capacity is a positive integer** between 1 and 10,000. It is fixed at
   creation — there is no event editing or deletion feature.
5. **Title** is trimmed and must be 1–120 characters.
6. **Date and time** are entered through an HTML `datetime-local` input (no
   timezone picker). The value is interpreted in the **server's local
   timezone**, stored as `timestamptz` (UTC) in PostgreSQL, and rendered back
   in the server's local timezone. For a real deployment a timezone selector
   (or `time_zone` column) would be added.
7. **New events must start in the future.** Rejecting past dates at creation
   catches typos. Existing events simply become "past" once their start time
   passes.
8. **Event listing** shows upcoming events first (soonest first), followed by
   past events (most recent first), each labelled.

## Sign-ups & waitlist

9. **Seats left = capacity − confirmed attendees.** Waitlisted people do not
   consume a seat; the waitlist has no size limit.
10. **One active registration per email per event**, compared
    case-insensitively (`Ada@Example.com` == `ada@example.com`). The original
    casing is preserved for display.
11. **Cancelled attendees may sign up again.** Cancellation is a soft status
    change (`status = 'cancelled'`), so the unique rule only applies to
    `confirmed` and `waitlisted` rows. A re-signup creates a new registration
    and joins the back of the line.
12. **Waitlist order is strictly first-come, first-served** using a monotonic
    sequence assigned at insert time (`attendees.seq`). Position 1 is the
    earliest waitlisted registration. A waitlisted attendee keeps their
    relative order until promoted or cancelled.
13. **Promotion happens only when a *confirmed* attendee cancels**, and only
    if a confirmed seat is actually free afterwards. Exactly one waitlisted
    attendee (the lowest `seq`) is promoted per cancellation.
14. **Cancelling a waitlisted registration** removes that person from the
    waitlist; no one is promoted.
15. **No automatic email notifications.** The promoted attendee sees their new
    status on the event page (their registration row moves to "Attendees").
    The organizer sees a banner on the event page after the cancellation:
    "X was promoted from the waitlist." Email would be the natural next step.
16. **Sign-ups close once the event has started** ("this event has already
    started"); cancellations remain allowed at any time so data can be cleaned
    up.

## Concurrency & data integrity

18. **Per-event serialization.** Sign-up and cancellation transactions lock
    the event row (`SELECT ... FROM events WHERE id = $1 FOR UPDATE`) before
    counting seats or touching the waitlist. This guarantees there is never
    overbooking, the waitlist order is deterministic, and two simultaneous
    cancellations cannot promote the same person twice.
19. **Database-level safety net.** A partial unique index
    `(event_id, lower(email)) WHERE status IN ('confirmed','waitlisted')`
    blocks duplicate active registrations even if application logic were
    bypassed. The capacity invariant is enforced by the application under the
    event lock (documented trade-off; a trigger/constraint could enforce it
    in-database but makes testing and evolution harder).
20. **Soft deletes / audit trail.** Cancelled rows are kept with
    `cancelled_at`; promoted rows keep `promoted_at`. Nothing is physically
    deleted on cancellation.

## Technical choices

21. **Monolith.** One Go binary serves HTML form endpoints, static CSS, and
    talks to PostgreSQL via `pgx/v5`. Server-rendered `html/template` pages
    with minimal vanilla CSS and no frontend framework or JavaScript build
    step.
22. **Schema migrations are plain SQL** embedded in the binary
    (`embed.FS`) and applied in order on startup, tracked in
    `schema_migrations`. No external migration tool is needed.
23. **Redirect-after-POST** for every mutation. Result messages are carried
    as a small typed flash code in the redirect query string (`?flash=...`)
    rather than a session cookie, because there is no login/session concept.
24. **Configuration via environment variables**: `ADDR` (default `:8080`) and
    `DATABASE_URL` (default points at the docker-compose database).
25. **No pagination** on the events list or attendee lists — the expected
    scale for the sample is small.
26. **IDs are UUIDs generated by PostgreSQL** (`gen_random_uuid()`), so no
    extra Go dependency is needed and IDs are not guessable/enumerable.
27. **Out of scope** (explicitly not built): payments, recurring events,
    editing/deleting events, organizer dashboards, email delivery, calendar
    exports, rate limiting, CAPTCHA, multi-tenant organizations, i18n.
