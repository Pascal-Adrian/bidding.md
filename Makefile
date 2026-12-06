# Targets never install dependencies; sqlc and goose must already be on PATH.

DATABASE_URL ?= postgres://bidding:bidding@localhost:5432/bidding?sslmode=disable
MIGRATIONS   := backend/db/migrations

.PHONY: dev down test test-e2e lint gen migrate

## dev: start postgres + mailpit, apply migrations, then run the backend in the foreground (Ctrl-C stops it)
dev:
	docker compose up -d --wait postgres mailpit
	$(MAKE) migrate
	docker compose up --build backend

## down: stop all containers (data volume is kept)
down:
	docker compose down

## test: run Go tests with the race detector, then the web unit tests (Vitest)
test:
	cd backend && go test -race ./...
	cd web && pnpm run test

## test-e2e: run the Playwright smoke tests (starts the Vite dev server itself)
test-e2e:
	cd web && pnpm run test:e2e

## lint: go vet the backend and ESLint the whole web workspace
lint:
	cd backend && go vet ./...
	cd web && pnpm run lint

## gen: regenerate sqlc code from db/queries
gen:
	cd backend && sqlc generate

## migrate: apply all pending goose migrations
migrate:
	goose -dir $(MIGRATIONS) postgres "$(DATABASE_URL)" up
