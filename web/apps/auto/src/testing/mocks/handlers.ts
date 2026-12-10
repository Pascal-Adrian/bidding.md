import { http, HttpResponse, ws } from 'msw'
import type { PlacedBid } from '@/features/auction/types/auction'
import type { ApiErrorResponse } from '@/features/auth/types/user'
import type { HealthResponse } from '@/features/health/types/health'
import type { SearchPage } from '@/features/search/types/search'
import type { RatesResponse } from '@/lib/rates-api'
import { auctionFixture, historyFixture } from '@/testing/mocks/auction'

// The live socket (/ws on the page's origin). Tests broadcast on it with live.broadcast(...).
export const live = ws.link(new URL('/ws', window.location.href).href.replace(/^http/, 'ws'))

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
  http.get('/api/auctions/:auctionId', () => HttpResponse.json(auctionFixture())),
  http.get('/api/auctions/:auctionId/bids', () => HttpResponse.json(historyFixture())),
  http.post('/api/auctions/:auctionId/bids', async ({ request }) => {
    const body = (await request.json()) as { amount: number; currency: 'EUR' }
    return HttpResponse.json<PlacedBid>(
      { id: 'b2', amount: body.amount, currency: body.currency, placedAt: new Date().toISOString() },
      { status: 201 },
    )
  }),
  // Answers every subscribe like the server; tests push auction messages themselves.
  live.addEventListener('connection', ({ client }) => {
    client.addEventListener('message', (event) => {
      const message = JSON.parse(String(event.data)) as { type: string; topic: string }
      client.send(JSON.stringify({ type: `${message.type}d`, topic: message.topic }))
    })
  }),
  http.get('/api/search', () => HttpResponse.json<SearchPage>({ items: [], page: 1, pageSize: 24, total: 0 })),
  http.get('/api/auth/me', () =>
    HttpResponse.json<ApiErrorResponse>(
      { error: { code: 'unauthenticated', message: 'log in first' } },
      { status: 401 },
    ),
  ),
]
