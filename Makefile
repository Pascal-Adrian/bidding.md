# Targets never install dependencies; sqlc and goose must already be on PATH.

DATABASE_URL ?= postgres://bidding:bidding@localhost:5432/bidding?sslmode=disable
MIGRATIONS   := backend/db/migrations

.PHONY: dev down test gen migrate

## dev: start postgres + mailpit, apply migrations, then run the backend in the foreground (Ctrl-C stops it)
dev:
	docker compose up -d --wait postgres mailpit
	$(MAKE) migrate
	docker compose up --build backend

## down: stop all containers (data volume is kept)
down:
	docker compose down

## test: run Go tests with the race detector
test:
	cd backend && go test -race ./...

## gen: regenerate sqlc code from db/queries
gen:
	cd backend && sqlc generate

## migrate: apply all pending goose migrations
migrate:
	goose -dir $(MIGRATIONS) postgres "$(DATABASE_URL)" up
