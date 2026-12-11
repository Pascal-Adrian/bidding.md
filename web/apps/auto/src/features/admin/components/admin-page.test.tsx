import { useState } from 'react'
import { describe, expect, it } from 'vitest'
import { screen, waitFor, within } from '@testing-library/react'
import { http, HttpResponse } from 'msw'
import { MemoryRouter } from 'react-router'
import en from '@/locales/en.json'
import { AdminPage } from '@/features/admin/components/admin-page'
import type { AdminDeal, AdminUser, ModeratorThread, QueueItem } from '@/features/admin/types/admin'
import type { AdminTab } from '@/features/admin/types/tabs'
import { server } from '@/testing/mocks/server'
import { renderWithProviders } from '@/testing/test-utils'

const MOD = 'mod-1'

const listing: QueueItem = {
  listingId: 'l1', title: '2017 Hyundai i30', description: 'One owner.', currency: 'EUR', startPrice: 810_000, reserve: 0,
  buyNow: 0, startPriceEur: 810_000, submittedAt: '2026-12-10T19:03:00Z', resubmitted: false, startsAt: null, endsAt: null,
  car: {
    make: 'Hyundai', model: 'i30', year: 2017, mileageKm: 96_000, fuel: 'petrol', gearbox: 'manual', drivetrain: 'fwd',
    body: 'hatchback', engineCc: 1591, powerHp: 120, color: 'white', vin: 'TMAD381UAJJ123456', region: 'chisinau',
    sector: 'botanica', highlights: '1.6 petrol, manual',
  },
  seller: { id: 's1', email: 'ana@example.md', name: 'Ana C.', since: '2026-12-01T00:00:00Z', sales: 0 },
  photos: ['/media/1.jpg', '/media/2.jpg', '/media/3.jpg'],
  checks: [
    { name: 'vin', ok: true },
    { name: 'photos', ok: false },
    { name: 'mileage', ok: true },
    { name: 'price', ok: true },
  ],
}

const deal: AdminDeal = {
  threadId: 't1', auctionId: 'a1', listingId: 'l2', title: '2015 Opel Astra', currency: 'EUR', auctionState: 'awaiting_completion',
  endedAt: '2026-12-03T18:05:00Z', price: 640_000, hasReserve: false, reserveMet: true,
  buyer: { id: 'b1', email: 'radu@example.md', name: 'Radu M.', steps: 1 },
  seller: { id: 's2', email: 'petru@example.md', name: 'Petru V.', steps: 1 },
  orderStatus: 'in_progress', deadlineAt: '2026-12-10T18:05:00Z', openedAt: '2026-12-03T18:05:00Z', overdueAt: null,
  reports: 1, status: 'reported',
}

const thread: ModeratorThread = {
  id: 't1', auctionId: 'a1', sellerId: 's2', buyerId: 'b1', role: 'moderator',
  messages: [
    { id: 'm1', authorId: 's2', authorRole: 'seller', body: 'Send a €500 deposit to my card first.', createdAt: '2026-12-03T18:40:00Z', reports: 1 },
    { id: 'm2', authorId: 'b1', authorRole: 'buyer', body: 'I pay at the meeting.', createdAt: '2026-12-03T18:52:00Z', reports: 0 },
  ],
}

const users: AdminUser[] = [
  {
    id: 'u1', email: 'sergiu@example.md', name: 'Sergiu B.', role: 'user', createdAt: '2026-11-01T00:00:00Z', emailVerified: true,
    phoneVerified: true, suspended: false, suspendedUntil: null, purchases: 0, sales: 0, backedOut: 1,
  },
  {
    id: 'u2', email: 'vlad@example.md', name: '', role: 'user', createdAt: '2026-11-02T00:00:00Z', emailVerified: true,
    phoneVerified: false, suspended: true, suspendedUntil: '2026-12-20T10:00:00Z', purchases: 1, sales: 0, backedOut: 0,
  },
]

function serve() {
  const calls: { url: string; body: unknown }[] = []
  const record = async ({ request }: { request: Request }) => {
    const text = await request.text()
    calls.push({ url: new URL(request.url).pathname, body: text ? JSON.parse(text) : null })
    return new HttpResponse(null, { status: 204 })
  }
  server.use(
    http.get('/api/admin/review-queue', () => HttpResponse.json({ listings: [listing] })),
    http.get('/api/admin/deals', () => HttpResponse.json({ deals: [deal] })),
    http.get('/api/admin/deals/t1/reports', () =>
      HttpResponse.json({
        reports: [{ messageId: 'm1', reporterId: 'b1', reporterRole: 'buyer', reason: 'Asks for a card deposit', reportedAt: '2026-12-03T19:00:00Z' }],
      }),
    ),
    http.get('/api/threads/t1', () => HttpResponse.json(thread)),
    http.post('/api/threads/t1/messages', async ({ request }) => {
      const { body } = (await request.json()) as { body: string }
      calls.push({ url: '/api/threads/t1/messages', body: { body } })
      return HttpResponse.json({ id: 'm9', authorId: MOD, authorRole: 'moderator', body, createdAt: new Date().toISOString() }, { status: 201 })
    }),
    http.get('/api/admin/users', () => HttpResponse.json({ users, total: 2, page: 1, pageSize: 50 })),
    http.get('/api/admin/events', () =>
      HttpResponse.json({
        events: [{ id: 7, name: 'messaging.message_reported', payload: { ThreadID: 't1', Reason: 'deposit' }, loggedAt: '2026-12-03T19:00:00Z' }],
        nextBefore: null,
      }),
    ),
    http.post('/api/admin/listings/:id/approve', record),
    http.post('/api/admin/listings/:id/reject', record),
    http.post('/api/admin/threads/:id/actions', record),
    http.post('/api/admin/users/:id/suspend', record),
    http.post('/api/admin/users/:id/reactivate', record),
  )
  return calls
}

function Page({ initial }: { initial: AdminTab }) {
  const [tab, setTab] = useState<AdminTab>(initial)
  return <AdminPage tab={tab} onTabChange={setTab} moderatorId={MOD} />
}

function renderPage(initial: AdminTab = 'queue') {
  return renderWithProviders(
    <MemoryRouter>
      <Page initial={initial} />
    </MemoryRouter>,
  )
}

describe('AdminPage', () => {
  it('shows the queue with counts and checks, approves, and sends a listing back with reasons', async () => {
    const calls = serve()
    const { user } = renderPage()

    // The first render of the file is slow (cold imports): wait longer than the default.
    expect(await screen.findByRole('heading', { name: '2017 Hyundai i30' }, { timeout: 3000 })).toBeInTheDocument()
    expect(screen.getByRole('tab', { name: new RegExp(en['admin.tab.queue']) })).toHaveTextContent(`${en['admin.tab.queue']} · 1`)
    await waitFor(() =>
      expect(screen.getByRole('tab', { name: new RegExp(en['admin.tab.deals']) })).toHaveTextContent(`${en['admin.tab.deals']} · 1`),
    )
    // The failed photo check flags the row and shows as "Needs a look".
    expect(screen.getByText('3 photos')).toBeInTheDocument()
    expect(screen.getByText(`${en['admin.review.checkFailed']}:`).parentElement).toHaveTextContent(en['admin.review.check.photos'])

    await user.click(screen.getByRole('button', { name: en['admin.review.approve'] }))
    await waitFor(() => expect(calls).toContainEqual({ url: '/api/admin/listings/l1/approve', body: {} }))

    await user.click(screen.getByRole('button', { name: en['admin.review.requestChanges'] }))
    await user.click(screen.getByRole('button', { name: en['admin.review.reason.photos'] }))
    await user.type(screen.getByLabelText(en['admin.review.messageToSeller']), 'Add the interior.')
    await user.click(screen.getByRole('button', { name: en['admin.review.send'] }))
    await waitFor(() =>
      expect(calls).toContainEqual({ url: '/api/admin/listings/l1/reject', body: { reason: 'Missing photos. Add the interior.' } }),
    )
  })

  it('shows a reported deal: the report, the outlined message, posts as Moderator and warns the seller', async () => {
    const calls = serve()
    const { user } = renderPage('deals')

    expect(await screen.findByText('Report from Radu M. (buyer): “Asks for a card deposit”')).toBeInTheDocument()
    const conversation = await screen.findByRole('list', { name: en['admin.deal.conversation'] })
    expect(within(conversation).getByText('Send a €500 deposit to my card first.')).toBeInTheDocument()
    expect(within(conversation).getByText(en['admin.deal.reported'])).toBeInTheDocument()
    expect(screen.getAllByText('1 of 5 steps')).toHaveLength(2) // buyer and seller

    await user.type(screen.getByLabelText(en['admin.deal.composerLabel']), 'Payments happen at the meeting.')
    await user.click(screen.getByRole('button', { name: en['complete.send'] }))
    expect(await within(conversation).findByText('Payments happen at the meeting.')).toBeInTheDocument()

    await user.click(screen.getByRole('button', { name: en['admin.action.warnSeller'] }))
    const dialog = await screen.findByRole('dialog')
    await user.click(within(dialog).getByRole('button', { name: en['admin.action.confirm'] }))
    expect(within(dialog).getByRole('alert')).toHaveTextContent(en['admin.action.error.noteRequired'])
    await user.type(within(dialog).getByLabelText(en['admin.action.warning']), 'No deposits before the meeting.')
    await user.click(within(dialog).getByRole('button', { name: en['admin.action.confirm'] }))
    await waitFor(() =>
      expect(calls).toContainEqual({
        url: '/api/admin/threads/t1/actions',
        body: { action: 'warn', userId: 's2', note: 'No deposits before the meeting.' },
      }),
    )
  })

  it('suspends for the chosen days and reactivates', async () => {
    const calls = serve()
    const { user } = renderPage('users')

    expect(await screen.findByText('Sergiu B.')).toBeInTheDocument()
    expect(screen.getByText(/backed out of 1 deal/)).toBeInTheDocument()
    await user.click(screen.getByRole('button', { name: `${en['admin.users.suspend']}: Sergiu B.` }))
    const dialog = await screen.findByRole('dialog')
    await user.click(within(dialog).getByLabelText('30 days'))
    await user.click(within(dialog).getByRole('button', { name: en['admin.users.suspend'] }))
    await waitFor(() => expect(calls).toContainEqual({ url: '/api/admin/users/u1/suspend', body: { days: 30, note: '' } }))

    await user.click(screen.getByRole('button', { name: `${en['admin.users.reactivate']}: vlad@example.md` }))
    await waitFor(() => expect(calls).toContainEqual({ url: '/api/admin/users/u2/reactivate', body: null }))
  })

  it('lists the event log', async () => {
    serve()
    renderPage('log')
    expect(await screen.findByText('messaging.message_reported')).toBeInTheDocument()
    expect(screen.getByText('ThreadID t1 · Reason deposit')).toBeInTheDocument()
  })
})
