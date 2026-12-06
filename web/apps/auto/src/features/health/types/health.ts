// Mirrors HealthResponse in api/openapi.yaml (GET /api/health).
export type HealthResponse = {
  status: 'ok' | 'unavailable'
  db: 'ok' | 'down'
}
