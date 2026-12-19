# MOVIQ Events — developer commands.
#
# One command to build everything and start the app:
#
#     make up
#
# `make up` starts PostgreSQL with Docker Compose (waiting until it is
# healthy), builds the server binary into bin/ and runs the app on
# http://localhost:8080. Press Ctrl+C to stop the app; PostgreSQL keeps
# running in the background (use `make db-down` to stop it).
#
# Requirements: Go 1.25+, Docker with Compose v2+ and GNU Make.
# Override defaults on the command line, e.g.:
#     make up ADDR=:9090
#     make up DATABASE_URL=postgres://user:pass@host:5432/db?sslmode=disable

GO             ?= go
DOCKER_COMPOSE ?= docker compose
ADDR           ?= :8080
DATABASE_URL   ?= postgres://moviq:moviq@localhost:5432/moviq?sslmode=disable

# Exported so the server started by `make up` / `make run` sees them, no
# matter whether recipes run through sh or cmd.exe.
export ADDR
export DATABASE_URL

GOEXE   := $(shell $(GO) env GOEXE)
BIN_DIR := bin
BIN     := $(BIN_DIR)/server$(GOEXE)

# On Windows, recipes may run through cmd.exe (which needs backslash paths)
# or through sh (Git Bash/WSL). Routing the binary and the directory removal
# through cmd /c keeps both cases working.
ifeq ($(OS),Windows_NT)
RUN_BIN    = cmd /c $(subst /,\,$(BIN))
REMOVE_BIN = cmd /c "if exist $(BIN_DIR) rmdir /s /q $(BIN_DIR)"
else
RUN_BIN    = ./$(BIN)
REMOVE_BIN = rm -rf $(BIN_DIR)
endif

.DEFAULT_GOAL := up
.PHONY: up run build db-up db-down db-reset db-logs docker-up docker-down docker-logs test vet fmt tidy clean help

# ------------------------------------------------------------------ run ---

# up: start PostgreSQL, build the server and run the app (one command).
up: db-up build
	@echo Starting MOVIQ Events on $(ADDR) - open http://localhost:8080 in your browser.
	@echo Press Ctrl+C to stop the server. PostgreSQL keeps running in the background.
	@$(RUN_BIN)

# run: alias for make up.
run: up

# build: compile the server binary into bin/.
build:
	@echo Building $(BIN) ...
	$(GO) build -o $(BIN) ./cmd/server

# ------------------------------------------------------------- database ---

# db-up: start PostgreSQL (moviq-postgres) and wait until it is healthy.
db-up:
	$(DOCKER_COMPOSE) up -d --wait db

# db-down: stop and remove the PostgreSQL container, keeping its data volume.
db-down:
	$(DOCKER_COMPOSE) down

# db-reset: wipe the database volume and start a fresh PostgreSQL.
db-reset:
	$(DOCKER_COMPOSE) down -v
	$(DOCKER_COMPOSE) up -d --wait db

# db-logs: follow PostgreSQL logs.
db-logs:
	$(DOCKER_COMPOSE) logs -f db

# docker-up: build the app image and start the whole stack in Docker (no Go needed).
docker-up:
	$(DOCKER_COMPOSE) up -d --build

# docker-down: stop the whole Docker stack.
docker-down:
	$(DOCKER_COMPOSE) down

# docker-logs: follow logs from the whole Docker stack.
docker-logs:
	$(DOCKER_COMPOSE) logs -f

# ------------------------------------------------------------ dev tools ---

# test: run the full test suite (starts PostgreSQL first).
test: db-up
	$(GO) test ./... -count=1

# vet: run go vet.
vet:
	$(GO) vet ./...

# fmt: format Go sources.
fmt:
	$(GO) fmt ./...

# tidy: tidy go.mod and go.sum.
tidy:
	$(GO) mod tidy

# clean: remove build output and the Go test cache.
clean:
	$(REMOVE_BIN)
	$(GO) clean -testcache

# help: list available targets.
help:
	@echo MOVIQ Events - available make targets:
	@echo   up        start PostgreSQL, build the server and run the app
	@echo   run       alias for up
	@echo   build     compile the server binary into bin/
	@echo   db-up     start PostgreSQL and wait until it is healthy
	@echo   db-down   stop the PostgreSQL container, keep its data
	@echo   db-reset  wipe the database volume and start fresh
	@echo   db-logs   follow PostgreSQL logs
	@echo   docker-up build the app image and start app + PostgreSQL in Docker
	@echo   docker-down stop the whole Docker stack
	@echo   docker-logs follow logs from the Docker stack
	@echo   test      run all tests, starting PostgreSQL first
	@echo   vet       run go vet
	@echo   fmt       format Go sources
	@echo   tidy      tidy go.mod and go.sum
	@echo   clean     remove bin/ and the Go test cache
	@echo   help      show this list
