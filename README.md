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

## Getting started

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

