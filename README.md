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

## Getting started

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

## Tests

```sh
go test ./...
```

Integration tests run against `TEST_DATABASE_URL` (defaults to the
docker-compose database, in a dedicated `moviq_test` schema that is migrated,
used and dropped per run). If PostgreSQL is unreachable, integration tests are
skipped with a notice.
