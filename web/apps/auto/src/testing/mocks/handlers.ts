import { http, HttpResponse } from 'msw'
import type { ApiErrorResponse } from '@/features/auth/types/user'
import type { HealthResponse } from '@/features/health/types/health'
import type { SearchPage } from '@/features/search/types/search'
import type { RatesResponse } from '@/lib/rates-api'

// Default API responses for tests: the happy path, with an anonymous visitor
// (no session). A test that needs another answer overrides a handler with server.use(...).
export const handlers = [
  http.get('/api/health', () => HttpResponse.json<HealthResponse>({ status: 'ok', db: 'ok' })),
  http.get('/api/rates', () =>
    HttpResponse.json<RatesResponse>({
      date: '2026-12-09',
      source: 'BNM',
      mdlPer: { EUR: '19.5000', USD: '17.9000', MDL: '1.0000' },
      mdlRoundTo: 100,
    }),
  ),
  http.get('/api/search', () => HttpResponse.json<SearchPage>({ items: [], page: 1, pageSize: 24, total: 0 })),
  http.get('/api/auth/me', () =>
    HttpResponse.json<ApiErrorResponse>(
      { error: { code: 'unauthenticated', message: 'log in first' } },
      { status: 401 },
    ),
  ),
]
