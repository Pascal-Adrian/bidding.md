# Targets never install dependencies; sqlc and goose must already be on PATH.

# Docs: PlantUML runs in its pinned Docker image; LaTeX uses the local TeX Live
# (latexmk + LuaLaTeX). Override LATEXMK to build in a container instead.
PLANTUML_IMAGE ?= plantuml/plantuml:1.2026.10
LATEXMK        ?= latexmk
LATEXMK_FLAGS  := -lualatex -interaction=nonstopmode -halt-on-error -file-line-error -outdir=build
DIAGRAM_DIRS   := architecture class patterns state sequence activity

DATABASE_URL ?= postgres://bidding:bidding@localhost:5432/bidding?sslmode=disable
# The full-stack e2e tests use their own database, so they never touch development data.
E2E_DATABASE_URL ?= postgres://bidding:bidding@localhost:5432/bidding_e2e?sslmode=disable
MIGRATIONS   := backend/db/migrations

.PHONY: dev down seed prod-up prod-down prod-logs test test-e2e test-e2e-stack lint gen migrate diagrams report-ass report-tpss reports slides docs-clean

## dev: start postgres + mailpit + adminer, apply migrations, then run backend + web in the foreground (Ctrl-C stops them)
dev:
	docker compose up -d --wait postgres mailpit adminer
	$(MAKE) migrate
	docker compose up --build backend web

## down: stop all containers (data volume is kept)
down:
	docker compose down

## seed: fill the development database with demo data (17 accounts, 30 car listings with photos,
## live, ending-soon and upcoming auctions); runs in the backend image so photos land in its media
## volume. Does nothing if the demo accounts already exist.
seed:
	docker compose up -d --wait postgres mailpit
	$(MAKE) migrate
	docker compose run --rm --build --no-deps --entrypoint /seed backend

## prod-up: build and start the production setup locally (docker-compose.prod.yml): Caddy on
## http://localhost (HTTP_PORT=8088 make prod-up if port 80 is taken), migrations applied first.
## Not a deployment: no domain, no TLS, no backups (ADR 0015).
PROD_COMPOSE := docker compose -f docker-compose.prod.yml
prod-up:
	$(PROD_COMPOSE) up -d --build

## prod-down: stop the production setup (its volumes are kept)
prod-down:
	$(PROD_COMPOSE) down

## prod-logs: follow the production setup's logs (JSON from the backend)
prod-logs:
	$(PROD_COMPOSE) logs -f

## test: run Go tests with the race detector, then the web unit tests (Vitest)
test:
	cd backend && go test -race ./...
	cd web && pnpm run test

## test-e2e: run the Playwright smoke tests (starts the Vite dev server itself)
test-e2e:
	cd web && pnpm run test:e2e

## test-e2e-stack: the full-stack Playwright tests (register → list → approve → bid → win) against the real
## backend serving the built app; starts postgres + mailpit, creates and migrates bidding_e2e first
test-e2e-stack:
	docker compose up -d --wait postgres mailpit
	docker compose exec -T postgres psql -U bidding -d bidding -tAc "SELECT 1 FROM pg_database WHERE datname = 'bidding_e2e'" | grep -q 1 \
		|| docker compose exec -T postgres createdb -U bidding bidding_e2e
	goose -dir $(MIGRATIONS) postgres "$(E2E_DATABASE_URL)" up
	cd web/apps/auto && E2E_DATABASE_URL="$(E2E_DATABASE_URL)" pnpm run test:e2e:stack

## lint: go vet the backend, ESLint the whole web workspace and type-check it (tsc -b)
lint:
	cd backend && go vet ./...
	cd web && pnpm run lint
	cd web && pnpm run typecheck

## gen: regenerate sqlc code from db/queries
gen:
	cd backend && sqlc generate

## migrate: apply all pending goose migrations
migrate:
	goose -dir $(MIGRATIONS) postgres "$(DATABASE_URL)" up

## diagrams: render docs/diagrams/<dir>/*.puml to docs/figures/<dir>/ (PNG for LaTeX, SVG for Markdown)
diagrams:
	@for d in $(DIAGRAM_DIRS); do \
		if ls docs/diagrams/$$d/*.puml >/dev/null 2>&1; then \
			echo "diagrams/$$d"; \
			mkdir -p docs/figures/$$d; \
			for fmt in png svg; do \
				docker run --rm -u $$(id -u):$$(id -g) -v "$(CURDIR)/docs:/docs" $(PLANTUML_IMAGE) \
					-t$$fmt -o /docs/figures/$$d /docs/diagrams/$$d || exit 1; \
			done; \
		fi; \
	done

## report-ass: build docs/report-ass/report-ass.pdf (ASS — software architecture)
report-ass:
	cd docs/report-ass && $(LATEXMK) $(LATEXMK_FLAGS) -jobname=report-ass main.tex
	cp docs/report-ass/build/report-ass.pdf docs/report-ass/report-ass.pdf

## report-tpss: build docs/report-tpss/report-tpss.pdf (TPSS — design patterns)
report-tpss:
	cd docs/report-tpss && $(LATEXMK) $(LATEXMK_FLAGS) -jobname=report-tpss main.tex
	cp docs/report-tpss/build/report-tpss.pdf docs/report-tpss/report-tpss.pdf

## reports: build both reports
reports: report-ass report-tpss

## slides: build both Beamer presentations
slides:
	cd docs/presentation-ass && $(LATEXMK) $(LATEXMK_FLAGS) -jobname=presentation-ass main.tex
	cp docs/presentation-ass/build/presentation-ass.pdf docs/presentation-ass/presentation-ass.pdf
	cd docs/presentation-tpss && $(LATEXMK) $(LATEXMK_FLAGS) -jobname=presentation-tpss main.tex
	cp docs/presentation-tpss/build/presentation-tpss.pdf docs/presentation-tpss/presentation-tpss.pdf

## docs-clean: remove LaTeX build directories (committed report PDFs are kept)
docs-clean:
	rm -rf docs/report-ass/build docs/report-tpss/build docs/presentation-ass/build docs/presentation-tpss/build
