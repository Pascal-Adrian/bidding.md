# Build stage: compile a static binary.
FROM golang:1.27.4-alpine AS build
WORKDIR /src
COPY . .
# -mod=readonly: fetch exactly what go.sum pins, never change go.mod.
RUN --mount=type=cache,target=/go/pkg/mod \
    --mount=type=cache,target=/root/.cache/go-build \
    CGO_ENABLED=0 go build -mod=readonly -trimpath -ldflags="-s -w" -o /out/ ./cmd/api ./cmd/seed
# Empty directory for uploaded photos (MEDIA_DIR). The runtime image has no shell to create it.
RUN mkdir -p /out/media

# Runtime stage: no shell, no package manager, non-root user.
FROM gcr.io/distroless/static-debian13:nonroot
COPY --from=build /out/api /api
# Development demo data (make seed); it refuses to run with APP_ENV=production.
COPY --from=build /out/seed /seed
# Owned by the non-root user: a named volume mounted here starts with this ownership, so the
# backend can write uploads to it.
COPY --from=build --chown=nonroot:nonroot /out/media /data/media
EXPOSE 8080
USER nonroot:nonroot
ENTRYPOINT ["/api"]
