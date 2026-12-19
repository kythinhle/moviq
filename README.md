# MOVIQ Events

A small Go + PostgreSQL monolith for capacity-limited events with an
automatic waitlist.

- **Create events** — title, date and time, capacity.
- **Sign up** — confirmed while seats remain; when the event is full, join
  the FIFO waitlist and see your position immediately.
- **Cancel** — a confirmed attendee can cancel; the first waitlisted person
  is promoted automatically.

Stack: Go (`net/http`, `html/template`, `pgx/v5`) + PostgreSQL 16. One
binary, server-rendered HTML, no JavaScript build. Full decision log:
[`ASSUMPTIONS.md`](ASSUMPTIONS.md).

## Setup and run

**Option A — Docker only (no Go or Make needed):**

```sh
docker compose up --build
```

This builds the Go server image (multi-stage `Dockerfile`), starts it with
PostgreSQL, and serves the app at <http://localhost:8080>. `docker compose
down` stops the stack; data persists in the `moviq-pgdata` volume. Host port
override: `APP_PORT=9090 docker compose up --build`.

**Option B — local Go development with Make** (Go 1.25+, Docker Compose v2+,
GNU Make):

```sh
make up
```

Starts PostgreSQL in Docker, builds `bin/server` with your local Go and runs
it on <http://localhost:8080>. `Ctrl+C` stops the app; PostgreSQL keeps
running in the background (`make db-down` stops it). Override defaults with
make variables, e.g. `make up ADDR=:9090`.

| Target(s) | Purpose |
| --- | --- |
| `up` / `run` | Start PostgreSQL, build the server locally, run the app |
| `build` | Compile the server into `bin/` |
| `db-up` / `db-down` / `db-reset` / `db-logs` | PostgreSQL lifecycle (`reset` wipes data) |
| `docker-up` / `docker-down` / `docker-logs` | Whole stack (app + PostgreSQL) in Docker |
| `test` | Run all tests (starts PostgreSQL first) |
| `vet` / `fmt` / `tidy` / `clean` / `help` | Dev chores |

Without Make (local Go workflow):

```sh
docker compose up -d db   # PostgreSQL on localhost:5432 (moviq / moviq / moviq)
go run ./cmd/server       # applies migrations, serves http://localhost:8080
```

Configuration: `ADDR` (default `:8080`) and `DATABASE_URL` (default
`postgres://moviq:moviq@localhost:5432/moviq?sslmode=disable`). In Docker,
`APP_PORT` sets the published host port (default `8080`) and `TZ` sets the
container timezone (default `UTC`).

## Routes

| Method | Path | Purpose |
| --- | --- | --- |
| GET | `/` | Event list |
| GET | `/events/new` | Create-event form |
| POST | `/events` | Create an event |
| GET | `/events/{id}` | Event page: details, seats left, attendees, waitlist |
| POST | `/events/{id}/signups` | Sign up (confirmed or waitlisted) |
| POST | `/attendees/{id}/cancel` | Cancel a registration (auto-promotes) |
| GET | `/healthz` | Liveness + database ping |

## How the waitlist works

- Sign-up and cancel run in a transaction that locks the event row
  (`SELECT ... FROM events ... FOR UPDATE`), so concurrent requests cannot
  overbook or double-promote.
- Sign-up is **confirmed** while confirmed attendees < capacity; otherwise
  it is appended to the waitlist and its 1-based position is returned
  immediately.
- Cancelling a confirmed registration frees the seat and, in the same
  transaction, promotes the lowest-sequence waitlisted attendee. Leaving the
  waitlist promotes nobody.
- Every mutation is redirect-after-POST; the event page shows the outcome
  (confirmed, waitlist position, who was promoted) in a flash banner.

## Assumptions

The essentials; the full list with reasoning is in
[`ASSUMPTIONS.md`](ASSUMPTIONS.md).

- **No authentication.** Anyone can create an event, sign up or cancel; the
  attendee UUID in the cancel URL is the only secret.
- **Identity = name + email.** One active (confirmed or waitlisted)
  registration per email per event, case-insensitive. Cancelled attendees
  may sign up again (back of the line).
- **Seats left = capacity − confirmed attendees.** Waitlisted people do not
  take a seat; the waitlist is unlimited and strictly FIFO.
- **Automatic promotion** when a confirmed attendee cancels (see above).
- **No emails.** Results appear as banners on the event page.
- **Fixed rules:** capacity is set at creation and not editable; new events
  must start in the future; sign-ups close once the event starts (cancel
  stays open); times use the server's local zone; title ≤ 120 chars,
  capacity 1–10,000, name ≤ 100 chars, valid email ≤ 254 chars.

## Key decisions and trade-offs

- **Per-event row lock for correctness.** Seat counting, positions and
  promotion are serialized on the event row, so concurrency is safe without
  retry logic. *Cost:* one writer at a time per event — irrelevant here;
  optimistic concurrency would add complexity for no practical gain.
- **FIFO by sequence, positions computed on read.** A `seq BIGSERIAL` column
  avoids timestamp ties; position is a `count(*)` up to that row, so
  cancelling or promoting never renumbers rows.
- **Database rules where cheap, code rules where not.** Duplicate active
  emails are blocked by a partial unique index on `(event_id, lower(email))`;
  the capacity limit is enforced in code under the event lock — simple and
  testable, but a path bypassing the service could overbook (a trigger or
  counter is the next hardening step).
- **Soft-delete cancellations.** Keeping `status = 'cancelled'` rows preserves
  history and allows re-sign-up; queries filter by status.
- **Stateless web layer.** Redirect-after-POST with typed flash codes in the
  query string (no sessions); flash text comes from fixed templates, is
  length-capped and escaped by `html/template`.
- **Server-rendered HTML, embedded assets, no JS, one dependency (pgx/v5).**
  Small surface, no build step, easy to test. *Cost:* full page reloads and
  hand-written forms/validation.
- **Embedded forward-only migrations** run at startup behind an advisory
  lock. *Cost:* no down migrations.

## Not done / next steps

- **Auth & ownership** — organizer login, event ownership, signed
  per-attendee cancel links (today anyone viewing the page can cancel).
- **Email notifications** — confirmed, waitlisted, promoted, cancelled;
  promoted attendees currently only find out by revisiting the page.
- **Hardening** — CSRF protection, rate limiting, a database-level capacity
  guard.
- **Event management** — editing/deleting events, changing capacity (raising
  capacity should promote waitlisted attendees).
- **UX & scale** — per-event timezones, live updates (SSE/HTMX), cancel
  confirmation, search/pagination.
- **Delivery** — app Dockerfile, CI (vet/test/build), browser end-to-end
  tests, injectable clock for time-based tests, accessibility/i18n review.

## Project layout

```text
cmd/server/           entry point: config, DB pool, migrations, HTTP server
internal/events/      domain model, validation, service interface, errors
internal/store/       PostgreSQL implementation, SQL migrations, integration tests
internal/web/         HTTP handlers, templates, embedded CSS, handler tests
Dockerfile            multi-stage build for the app container
docker-compose.yml    app + PostgreSQL 16 stack
Makefile              local-dev commands and shortcuts
ASSUMPTIONS.md        full list of assumptions and rationale
```

## Tests

```sh
go test ./...      # or: make test (starts PostgreSQL first)
```

- `internal/events` — unit tests: validation, IDs, helpers, errors.
- `internal/web` — HTTP handler tests against an in-memory fake service.
- `internal/store` — integration tests on real PostgreSQL: capacity, FIFO
  positions, duplicate emails, promotion, re-signup, and concurrency
  (24 parallel sign-ups on a 3-seat event; 2 parallel cancels each promoting
  one waitlisted attendee).

Integration tests each use a throwaway `moviq_test_<pid>_<n>` schema
(created, migrated, dropped), so dev data is never touched; without
PostgreSQL they skip with a notice.

