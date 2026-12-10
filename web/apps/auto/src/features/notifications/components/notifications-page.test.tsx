import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { screen, waitFor } from '@testing-library/react'
import { http, HttpResponse } from 'msw'
import { MemoryRouter, Route, Routes } from 'react-router'
import en from '@/locales/en.json'
import { NotificationsPage } from '@/features/notifications/components/notifications-page'
import type { Notification, NotificationPage } from '@/features/notifications/types/notification'
import { server } from '@/testing/mocks/server'
import { renderWithProviders } from '@/testing/test-utils'

const now = new Date('2026-12-10T12:00:00Z')

function notification(over: Partial<Notification>): Notification {
  return {
    id: 'n1', kind: 'outbid', role: 'bidder', auctionId: 'a1', listingId: 'l1', listingTitle: '2018 VW Passat',
    amount: 1_560_000, currency: 'EUR', createdAt: '2026-12-10T11:30:00Z', readAt: null, ...over,
  }
}

function serve(list: Notification[]) {
  const read: string[] = []
  let readAll = 0
  server.use(
    http.get('/api/notifications', () =>
      HttpResponse.json<NotificationPage>({
        notifications: list,
        unreadCount: list.filter((n) => !n.readAt).length,
        nextBefore: null,
      }),
    ),
    http.post('/api/notifications/read-all', () => {
      readAll++
      return new HttpResponse(null, { status: 204 })
    }),
    http.post('/api/notifications/:id/read', ({ params }) => {
      read.push(String(params.id))
      return new HttpResponse(null, { status: 204 })
    }),
  )
  return { read, readAll: () => readAll }
}

function renderPage() {
  return renderWithProviders(
    <MemoryRouter initialEntries={['/notifications']}>
      <Routes>
        <Route path="/notifications" element={<NotificationsPage />} />
        <Route path="/auctions/:id" element={<p>auction page</p>} />
        <Route path="/deals/:id" element={<p>deal page</p>} />
      </Routes>
    </MemoryRouter>,
  )
}

describe('NotificationsPage', () => {
  beforeEach(() => {
    vi.useFakeTimers({ toFake: ['Date'] })
    vi.setSystemTime(now)
  })
  afterEach(() => vi.useRealTimers())

  it('groups notifications by day and writes them from kind + role', async () => {
    serve([
      notification({ id: 'n1' }),
      notification({ id: 'n2', kind: 'auction_won', role: 'buyer', amount: 1_520_000, createdAt: '2026-12-09T10:00:00Z', readAt: '2026-12-09T11:00:00Z' }),
      notification({ id: 'n3', kind: 'reserve_not_met', role: 'seller', createdAt: '2026-12-01T10:00:00Z' }),
    ])
    renderPage()

    expect(await screen.findByRole('heading', { name: en['notifications.today'] })).toBeInTheDocument()
    expect(screen.getByRole('heading', { name: en['notifications.yesterday'] })).toBeInTheDocument()
    expect(screen.getByRole('heading', { name: en['notifications.earlier'] })).toBeInTheDocument()
    expect(screen.getByText('2018 VW Passat: the high bid is now €15,600.')).toBeInTheDocument()
    expect(screen.getByText(en['notifications.won.title'])).toBeInTheDocument()
    expect(screen.getByText(en['notifications.reserveSeller.title'])).toBeInTheDocument()
  })

  it('marks everything read', async () => {
    const api = serve([notification({})])
    const { user } = renderPage()
    await user.click(await screen.findByRole('button', { name: en['notifications.markAllRead'] }))
    await waitFor(() => expect(api.readAll()).toBe(1))
  })

  it('opens the target and marks the notification read', async () => {
    const api = serve([notification({ id: 'n9', kind: 'auction_won', role: 'buyer' })])
    const { user } = renderPage()
    await user.click(await screen.findByRole('button', { name: new RegExp(en['notifications.won.title']) }))
    expect(await screen.findByText('deal page')).toBeInTheDocument()
    expect(api.read).toEqual(['n9'])
  })

  it('has nothing to mark when everything is read', async () => {
    serve([notification({ readAt: '2026-12-10T11:40:00Z' })])
    renderPage()
    expect(await screen.findByText(en['notifications.outbid.title'])).toBeInTheDocument()
    expect(screen.getByRole('button', { name: en['notifications.markAllRead'] })).toBeDisabled()
  })
})
