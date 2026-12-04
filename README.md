# bidding.md

Online auction platform for the Moldovan market (cars first: `auto.bidding.md`).
See `CLAUDE.md` for architecture and conventions.

## Backend

Requirements: Go 1.27+.

```sh
cd backend
go run ./cmd/api          # starts on :8080
curl localhost:8080/health   # {"status":"ok"}
go test -race ./...
```

Configuration (environment variables):

| Variable | Default | Values |
|---|---|---|
| `APP_ENV` | `development` | `development` (text logs), `production` (JSON logs) |
| `HTTP_ADDR` | `:8080` | listen address |
| `LOG_LEVEL` | `info` | `debug`, `info`, `warn`, `error` |
| `SHUTDOWN_TIMEOUT` | `10s` | Go duration; time allowed to drain requests on SIGINT/SIGTERM |
