# Production image: the Go backend with the built auto SPA (ADR 0013, ADR 0015).
# Built from the repository root: docker compose -f docker-compose.prod.yml build
# (the development image is backend/Dockerfile).

# Stage 1: build the SPA. pnpm is installed at the version CI and Volta use; dependencies come
# only from pnpm-lock.yaml (--frozen-lockfile fails instead of changing it).
FROM node:26.14.0-alpine AS web
RUN npm install -g pnpm@10.34.5
WORKDIR /web
# Manifests first, so the install layer is reused until a dependency changes.
COPY web/package.json web/pnpm-lock.yaml web/pnpm-workspace.yaml web/.npmrc ./
COPY web/apps/auto/package.json apps/auto/
COPY web/packages/api/package.json packages/api/
COPY web/packages/ui/package.json packages/ui/
RUN --mount=type=cache,target=/pnpm-store pnpm install --frozen-lockfile --store-dir /pnpm-store
COPY web/ ./
RUN pnpm --filter @bidding/auto run build

# Stage 2: compile static binaries: the server and the migration runner (no seed: demo data
# is for development only).
FROM golang:1.27.4-alpine AS api
WORKDIR /src
COPY backend/ ./
# -mod=readonly: fetch exactly what go.sum pins, never change go.mod.
RUN --mount=type=cache,target=/go/pkg/mod \
    --mount=type=cache,target=/root/.cache/go-build \
    CGO_ENABLED=0 go build -mod=readonly -trimpath -ldflags="-s -w" -o /out/ ./cmd/api ./cmd/migrate
# Empty directory for uploaded photos; the runtime image has no shell to create it.
RUN mkdir -p /out/media

# Stage 3: runtime. No shell, no package manager, non-root user.
FROM gcr.io/distroless/static-debian13:nonroot
COPY --from=api /out/api /api
COPY --from=api /out/migrate /migrate
COPY --from=web /web/apps/auto/dist /web
# Owned by the non-root user, so a named volume mounted here is writable.
COPY --from=api --chown=nonroot:nonroot /out/media /data/media
ENV APP_ENV=production \
    WEB_DIR=/web \
    MEDIA_DIR=/data/media
EXPOSE 8080
USER nonroot:nonroot
ENTRYPOINT ["/api"]
