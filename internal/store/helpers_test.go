package store_test

import (
	"context"
	"fmt"
	"os"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"moviq/internal/events"
	"moviq/internal/store"
)

const defaultTestDatabaseURL = "postgres://moviq:moviq@localhost:5432/moviq?sslmode=disable"

var schemaCounter atomic.Int64

// newTestEnv returns a Store backed by a brand-new, freshly migrated
// PostgreSQL schema, so tests are fully isolated from each other and from
// development data. If PostgreSQL is unreachable the test is skipped so the
// unit suite still passes without Docker.
func newTestEnv(t *testing.T) (*store.Store, *pgxpool.Pool) {
	t.Helper()

	dbURL := os.Getenv("TEST_DATABASE_URL")
	if dbURL == "" {
		dbURL = defaultTestDatabaseURL
	}

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	admin, err := pgxpool.New(ctx, dbURL)
	if err != nil {
		t.Skipf("skipping integration test: invalid TEST_DATABASE_URL: %v", err)
	}
	if err := admin.Ping(ctx); err != nil {
		admin.Close()
		t.Skipf("skipping integration test: PostgreSQL is not reachable (%v); start it with `docker compose up -d`", err)
	}

	schema := fmt.Sprintf("moviq_test_%d_%d", os.Getpid(), schemaCounter.Add(1))
	dropSchema := func() {
		cleanupCtx, cancelCleanup := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancelCleanup()
		if _, err := admin.Exec(cleanupCtx, `DROP SCHEMA IF EXISTS `+schema+` CASCADE`); err != nil {
			t.Logf("drop test schema %s: %v", schema, err)
		}
	}
	if _, err := admin.Exec(ctx, `CREATE SCHEMA `+schema); err != nil {
		admin.Close()
		t.Fatalf("create test schema: %v", err)
	}

	cfg, err := pgxpool.ParseConfig(dbURL)
	if err != nil {
		dropSchema()
		admin.Close()
		t.Fatalf("parse TEST_DATABASE_URL: %v", err)
	}
	// Every pooled connection works inside the test schema only.
	cfg.ConnConfig.RuntimeParams["search_path"] = schema

	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		dropSchema()
		admin.Close()
		t.Fatalf("connect to test schema: %v", err)
	}
	if err := store.Migrate(ctx, pool); err != nil {
		pool.Close()
		dropSchema()
		admin.Close()
		t.Fatalf("migrate test schema: %v", err)
	}

	t.Cleanup(func() {
		pool.Close()
		dropSchema()
		admin.Close()
	})
	return store.New(pool), pool
}

func testCtx(t *testing.T) context.Context {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	t.Cleanup(cancel)
	return ctx
}

func mustCreateEvent(t *testing.T, svc *store.Store, title string, capacity int) events.Event {
	t.Helper()
	e, err := svc.CreateEvent(testCtx(t), events.CreateEventInput{
		Title:    title,
		StartsAt: time.Now().Add(48 * time.Hour),
		Capacity: capacity,
	})
	if err != nil {
		t.Fatalf("CreateEvent(%q): %v", title, err)
	}
	return e
}

func mustSignup(t *testing.T, svc *store.Store, eventID, name, email string) events.SignupResult {
	t.Helper()
	res, err := svc.Signup(testCtx(t), eventID, events.SignupInput{Name: name, Email: email})
	if err != nil {
		t.Fatalf("Signup(%s): %v", email, err)
	}
	return res
}
