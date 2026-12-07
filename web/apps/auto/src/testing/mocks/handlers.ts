import { http, HttpResponse } from 'msw'
import type { ApiErrorResponse } from '@/features/auth/types/user'
import type { HealthResponse } from '@/features/health/types/health'

// Default API responses for tests: the happy path, with an anonymous visitor
// (no session). A test that needs another answer overrides a handler with server.use(...).
export const handlers = [
  http.get('/api/health', () => HttpResponse.json<HealthResponse>({ status: 'ok', db: 'ok' })),
  http.get('/api/auth/me', () =>
    HttpResponse.json<ApiErrorResponse>(
      { error: { code: 'unauthenticated', message: 'log in first' } },
      { status: 401 },
    ),
  ),
]
