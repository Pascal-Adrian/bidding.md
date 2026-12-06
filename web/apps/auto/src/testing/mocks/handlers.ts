import { http, HttpResponse } from 'msw'
import type { HealthResponse } from '@/features/health/types/health'

// Default API responses for tests: the happy path. A test that needs another
// answer overrides a handler with server.use(...).
export const handlers = [
  http.get('/api/health', () => HttpResponse.json<HealthResponse>({ status: 'ok', db: 'ok' })),
]
