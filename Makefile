# Targets never install dependencies; sqlc and goose must already be on PATH.

# Docs: PlantUML runs in its pinned Docker image; LaTeX uses the local TeX Live
# (latexmk + LuaLaTeX). Override LATEXMK to build in a container instead.
PLANTUML_IMAGE ?= plantuml/plantuml:1.2026.10
LATEXMK        ?= latexmk
LATEXMK_FLAGS  := -lualatex -interaction=nonstopmode -halt-on-error -file-line-error -outdir=build
DIAGRAM_DIRS   := architecture class patterns state sequence activity

DATABASE_URL ?= postgres://bidding:bidding@localhost:5432/bidding?sslmode=disable
MIGRATIONS   := backend/db/migrations

.PHONY: dev down test test-e2e lint gen migrate diagrams report-ass report-tpss reports slides docs-clean

## dev: start postgres + mailpit + adminer, apply migrations, then run backend + web in the foreground (Ctrl-C stops them)
dev:
	docker compose up -d --wait postgres mailpit adminer
	$(MAKE) migrate
	docker compose up --build backend web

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
