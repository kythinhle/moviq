# MOVIQ Events

A small monolith for capacity-limited events with an automatic waitlist.

- Organizers create events (title, date & time, capacity).
- Attendees sign up with name + email. Seats are confirmed while capacity
  lasts; when the event is full, sign-ups join a FIFO waitlist and see their
  position.
- When a confirmed attendee cancels, the first waitlisted person is promoted
  automatically.

Built with **Go** (standard library `net/http` + `html/template`) and
**PostgreSQL 16** (`pgx/v5`). No JavaScript framework, no build step.

See [`ASSUMPTIONS.md`](ASSUMPTIONS.md) for the decisions made where the brief
left room for interpretation.

## Requirements

- Go 1.25+ (required by `pgx/v5`)
- Docker (for PostgreSQL)
- GNU Make (optional, for the one-command workflow below)

## How to set up and run the app

### One command

```sh
make up
```

`make up` starts PostgreSQL with Docker Compose (waiting until it is
healthy), builds the server binary into `bin/` and runs the app on
<http://localhost:8080>. Press `Ctrl+C` to stop the app; PostgreSQL keeps
running in the background (`make db-down` stops it).

Overrides are passed as make variables, e.g. `make up ADDR=:9090`.

### Make targets

| Target     | What it does                                          |
| ---------- | ----------------------------------------------------- |
| `up`       | Start PostgreSQL, build the server and run the app    |
| `run`      | Alias for `up`                                        |
| `build`    | Compile the server binary into `bin/`                 |
| `db-up`    | Start PostgreSQL and wait until it is healthy         |
| `db-down`  | Stop the PostgreSQL container, keep its data          |
| `db-reset` | Wipe the database volume and start fresh              |
| `db-logs`  | Follow PostgreSQL logs                                |
| `test`     | Run all tests, starting PostgreSQL first              |
| `vet`      | Run `go vet ./...`                                    |
| `fmt`      | Format Go sources                                     |
| `tidy`     | Tidy `go.mod` and `go.sum`                            |
| `clean`    | Remove `bin/` and the Go test cache                   |
| `help`     | List all targets                                      |

### Manual steps

1. Start PostgreSQL:

   ```sh
   docker compose up -d
   ```

   This starts `moviq-postgres` on `localhost:5432` with user/password/db
   `moviq` / `moviq` / `moviq`.

2. Run the server (migrations are applied automatically at startup):

   ```sh
   go run ./cmd/server
   ```

   Open <http://localhost:8080>.

### Configuration

| Variable       | Default                                                      | Description              |
| -------------- | ------------------------------------------------------------ | ------------------------ |
| `ADDR`         | `:8080`                                                      | HTTP listen address      |
| `DATABASE_URL` | `postgres://moviq:moviq@localhost:5432/moviq?sslmode=disable` | PostgreSQL connection    |

## Routes

| Method | Path                     | Purpose                                       |
| ------ | ------------------------ | --------------------------------------------- |
| GET    | `/`                      | Event list                                    |
| GET    | `/events/new`            | Create-event form                             |
| POST   | `/events`                | Create an event                              |
| GET    | `/events/{id}`           | Event page: details, seats left, lists        |
| POST   | `/events/{id}/signups`   | Sign up (confirmed or waitlisted)             |
| POST   | `/attendees/{id}/cancel` | Cancel a registration (auto-promotes)         |
| GET    | `/healthz`               | Liveness + database ping                      |

## How the waitlist works

- Sign-ups check free seats inside a transaction that locks the event row
  (`SELECT ... FOR UPDATE`), so concurrent requests cannot overbook.
- While confirmed attendees are fewer than the capacity, a sign-up is
  **confirmed**; otherwise it is appended to the waitlist and its 1-based
  position is returned immediately.
- Cancelling a confirmed registration frees the seat and, in the same
  transaction, promotes the waitlisted registration with the lowest sequence
  number (FIFO). Cancelling a waitlisted registration just removes it from the
  queue.
- Every mutation is redirect-after-POST; the event page announces the result
  (confirmed, waitlist position, promotion) in a flash banner.

## Assumptions

The brief left several details open. The complete list with reasoning lives
in [`ASSUMPTIONS.md`](ASSUMPTIONS.md); the ones that shape the app most:

- **No authentication.** Organizer and attendee are unauthenticated roles:
  anyone can create an event, sign up, or cancel. Suitable for a sample, not
  production.
- **Attendee identity is name + email; cancel is one click.** Each
  registration has a UUID that acts as a capability token in
  `/attendees/{id}/cancel`; anyone viewing the event page can cancel a
  registration.
- **One active registration per email per event**, compared
  case-insensitively. Cancelled attendees may sign up again (new row, back
  of the line).
- **Seats left = capacity − confirmed attendees.** Waitlisted people do not
  take a seat; the waitlist is unlimited and strictly FIFO.
- **Promotion is automatic at cancellation time.** When a confirmed attendee
  cancels and a seat is free, the waitlisted registration with the lowest
  sequence number is promoted in the same transaction. Cancelling a
  waitlisted registration promotes nobody.
- **No email notifications.** The event page announces confirmed / waitlist
  position / promotion in a flash banner; a promoted attendee sees their row
  move to "Attendees".
- **Capacity is fixed at creation** (no event editing); new events must
  start in the future; sign-ups close once the event has started, while
  cancellation stays open.
- **Time zone:** the `datetime-local` input is interpreted in the server's
  local timezone, stored as `timestamptz` (UTC) and rendered in server local
  time.
- **Validation limits:** title 1–120 chars, capacity 1–10,000, name 1–100
  chars, email ≤ 254 chars matching `local@domain.tld`.

## Key decisions and trade-offs (and why)

- **Postgres row lock as the concurrency primitive.** `Signup` and `Cancel`
  run in a transaction that starts with
  `SELECT ... FROM events WHERE id = $1 FOR UPDATE`. This serializes seat
  counting, waitlist position assignment and promotion decisions per event
  with no extra infrastructure. *Trade-off:* one writer at a time per event;
  irrelevant at this scale. Optimistic concurrency (version column + retries)
  and serializable isolation were considered but add complexity without a
  practical benefit here.
- **Monotonic sequence for waitlist order (`attendees.seq BIGSERIAL`).**
  `created_at` can tie at timestamp resolution; a sequence makes FIFO
  deterministic and positions a simple count
  (`count(*) ... AND seq <= current.seq`) computed on read.
  *Trade-off:* positions are recalculated per read instead of stored, so
  cancelling/promoting never requires renumbering rows.
- **One active registration per email enforced in the database.** A partial
  unique index on `(event_id, lower(email)) WHERE status IN ('confirmed',
  'waitlisted')` backs the application check. *Trade-off:* cancelled rows are
  kept as a soft delete (audit trail, re-signup allowed), so queries filter
  by `status`.
- **Capacity enforced in application code under the event lock, not by a
  database trigger.** Keeps migrations simple and testable. *Trade-off:* a
  code path bypassing the service could overbook; a constraint trigger or a
  seats-remaining counter with a `CHECK` is the next hardening step.
- **Redirect-after-POST with typed flash codes in the query string** instead
  of sessions. No cookies or server state; flash text is derived from fixed
  templates and escaped by `html/template`. *Trade-off:* longer URLs, and
  parameters are display-only (length-capped).
- **Server-rendered HTML, embedded templates/CSS, no JavaScript.** One
  binary, no build step, easy to test. *Trade-off:* no live updates or
  client-side interactivity; every action is a full page load.
- **Embedded forward-only SQL migrations applied at startup** behind a
  PostgreSQL advisory lock, tracked in `schema_migrations`. No external tool;
  safe with parallel instances. *Trade-off:* no down migrations.
- **UUID primary keys generated by Postgres (`gen_random_uuid()`)** — no
  extra Go dependency, unguessable IDs double as capability tokens; UUIDs
  are cast to `text` at the SQL boundary so the domain package stays free of
  driver types. *Trade-off:* slightly larger indexes than bigints.
- **Go + pgx/v5 + `net/http` standard mux.** One dependency besides the
  standard library keeps the app small and explicit. *Trade-off:* hand-written
  forms/validation instead of a framework.

## What is not done, and what I would do next

Explicitly out of scope for the sample, roughly in priority order:

1. **Authentication and authorization.** Organizer login and event ownership;
   per-attendee signed cancel links (today the attendee UUID is the only
   secret and the event page shows a Cancel button to everyone).
2. **Email notifications** for confirmed, waitlisted, promoted and cancelled.
   The promoted attendee is currently not told — they only see it when they
   revisit the page.
3. **CSRF protection and rate limiting** on the public POST endpoints (plus
   a CAPTCHA if this were public).
4. **Editing and deleting events, changing capacity.** Raising capacity should
   promote waitlisted attendees; lowering it needs a policy.
5. **Per-event timezone** (currently server-local) and recurring events.
6. **Database-level capacity guard** (constraint trigger) or a denormalized
   seats counter so the invariant survives a code path that bypasses the
   service.
7. **Live updates and small UX polish**: SSE/HTMX updates instead of reloads,
   a confirm step before cancelling, search/pagination on the event list.
8. **Observability and delivery**: structured request logs, metrics, an app
   Dockerfile and CI running vet, tests and a build on every push.
9. **More tests**: browser end-to-end tests, fuzzing of form parsing, and an
   injectable clock to avoid SQL time-travel in "event has started" tests.
10. **Accessibility and i18n review** beyond the basics (labels,
    `aria-invalid`, focus styles) already in place.

## Roughly how long I actually spent

About **2 hours** end-to-end in a single AI-assisted session: environment
investigation and setup (~15 min), data layer and web features with manual
smoke tests after each feature (~50 min), automated tests (~25 min), and the
Makefile plus this documentation (~30 min).

## Project structure

```text
cmd/server/           entry point: config, DB pool, migrations, HTTP server
internal/events/      domain model, validation rules, service interface, errors
internal/store/       PostgreSQL implementation, embedded SQL migrations, tests
internal/web/         HTTP handlers, html/template views, embedded static CSS
docker-compose.yml    PostgreSQL 16 for local development
Makefile              one-command build/run workflow and dev tasks
ASSUMPTIONS.md        decisions made where the brief left room
```

## Tests

```sh
go test ./...
```

- `internal/events` — unit tests for validation, IDs, helpers and error types.
- `internal/web` — HTTP handler tests against an in-memory fake service
  (status codes, redirects, flash codes, rendered templates).
- `internal/store` — integration tests against real PostgreSQL covering
  capacity, FIFO waitlist positions, duplicate emails, automatic promotion,
  re-sign-up after cancelling, and concurrency (24 simultaneous sign-ups on a
  3-seat event; two simultaneous cancellations promoting both waitlisted
  attendees exactly once).

Integration tests connect to `TEST_DATABASE_URL` (defaults to the
docker-compose database). Each test creates its own `moviq_test_<pid>_<n>`
schema, applies the embedded migrations and drops the schema afterwards, so
tests are isolated and never touch development data. If PostgreSQL is
unreachable, the integration tests are skipped with a notice and the rest of
the suite still passes.

## AI usage notes

The project was built in a single session with an AI coding assistant (Cline)
driving the terminal and editor. Most of the code was AI-generated; below are
the moments where its output was rejected, corrected or significantly
changed, and what was verified rather than trusted.

### Moments where AI output was rejected, corrected or changed

1. **Runtime logs committed to git, plus a damaged `.gitignore`.** After the
   first web commit, the assistant's `git add -A` swept `server.log` and
   `server.err.log` (left over from a background smoke test) into the commit,
   and an earlier edit had also overwritten the `# --- Local tooling ---`
   header in `.gitignore`. Rejected: removed both logs from the index and
   deleted the files, restored the `.gitignore` header, added `*.log`, and
   amended the commit. From then on `git show --stat` was checked after every
   commit. A later commit body also got mangled by PowerShell expanding
   `$(GOEXE)` and backtick sequences inside a double-quoted string; it was
   amended using a single-quoted here-string.
2. **A POSIX-style Makefile that does not work on this machine.** GNU Make
   here advertises `SHELL=sh.exe` but actually executes recipes through
   `cmd.exe` when `sh` is not on PATH: a probe recipe using `FOO=bar sh -c`
   failed with cmd's "not recognized" error, `rm` did not exist, and `cmd`
   rejects forward-slash binary paths (`bin/server.exe`). The conventional
   POSIX Makefile (env-prefix assignments, `rm -rf`, `echo.`) was discarded in
   favour of Make-level `export`, `cmd /c bin\server.exe` and `cmd /c rmdir`
   on Windows (with POSIX fallbacks), and every target (`help`, `clean`,
   `build`, `db-reset`, `test`, `up`) was executed for real afterwards.
3. **Placeholder and junk artifacts left in generated code.** Several
   first-pass outputs were not good enough and were replaced: a stray
   `.inspect-marker` CSS rule, a placeholder test that asserted on a
   meaningless `"Stat-value"` string, a `bodyContains` helper calling a
   non-existent `containsString` function (replaced with `strings.Contains`),
   an awkward `errors.As(err, new(*events.ValidationError))` double-call
   pattern, and the template grammar bug `1 seats left` (now pluralised
   conditionally). Each was caught by reading the diff and re-running
   `gofmt`, `go vet` and the test suite.

### Things I did not trust and checked myself

- **The Go version bump.** `go get pgx/v5@latest` silently raised `go.mod`
  from 1.23 to 1.25. This was spotted in the command output and carried into
  the README requirements instead of keeping the scaffold's original claim.
- **That the integration tests really ran.** The store suite was re-run with
  `-v` and the 13 `--- PASS` lines (no `--- SKIP`) confirmed a live
  PostgreSQL connection and the per-test `search_path` schema isolation.
- **The concurrency claims.** Rather than trusting the locking argument,
  tests fire 24 simultaneous sign-ups at a 3-seat event and two simultaneous
  cancellations, asserting exact seat counts, unique positions 1..21 and one
  promotion per waitlisted attendee.
- **Environment and tool behaviour.** Probing confirmed that
  `go build -o bin/server.exe` creates `bin/`, that `cmd` needs backslash
  paths, that Compose `--wait` blocks until healthy, that migrations apply on
  a fresh volume, and that each HTTP flow (flash banners, 422s, 404s,
  promotion) works against the running binary — not just in unit tests.
- **Escaping of flash messages.** Flash text is assembled from query-string
  parameters; real responses were inspected (e.g. `&#39;`) to confirm
  `html/template` escaping is in effect, in addition to tests asserting it.

