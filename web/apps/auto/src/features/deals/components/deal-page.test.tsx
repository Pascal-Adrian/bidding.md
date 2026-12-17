import { describe, expect, it } from 'vitest'
import { screen, waitFor, within } from '@testing-library/react'
import { http, HttpResponse } from 'msw'
import { MemoryRouter } from 'react-router'
import en from '@/locales/en.json'
import { DealPage } from '@/features/deals/components/deal-page'
import type { Deal, Order, ThreadView } from '@/features/deals/types/deal'
import { live } from '@/testing/mocks/handlers'
import { server } from '@/testing/mocks/server'
import { renderWithProviders } from '@/testing/test-utils'

function order(over: Partial<Order> = {}): Order {
  return {
    id: 'o1', auctionId: 'a1', listingId: 'l1', listingTitle: '2018 VW Passat', role: 'buyer', status: 'in_progress',
    price: 1_520_000, currency: 'EUR', deadlineAt: '2026-12-17T21:14:00Z',
    fee: { status: 'paid', amount: 43_800, currency: 'EUR' },
    checklist: { steps: [true, true, true, false], otherStepsDone: 2, otherConfirmed: false },
    contact: { role: 'seller', email: 'ion@example.md', phone: '+37369123456' },
    ...over,
  }
}

const thread: ThreadView = {
  id: 't1', auctionId: 'a1', listingId: 'l1', sellerId: 's1', buyerId: 'b1', openedAt: '2026-12-10T21:14:00Z', role: 'buyer',
  messages: [{ id: 'm1', authorId: 's1', authorRole: 'seller', body: 'When can you come to see the car?', createdAt: '2026-12-10T19:20:00Z' }],
}

function serve(o: Order | null, deal?: Deal) {
  const steps: unknown[] = []
  const sent: unknown[] = []
  const reports: string[] = []
  server.use(
    http.get('/api/auctions/a1/order', () =>
      o ? HttpResponse.json(o) : HttpResponse.json({ error: { code: 'not_found', message: 'no order' } }, { status: 404 }),
    ),
    http.get('/api/auctions/a1/deal', () => HttpResponse.json(deal)),
    http.get('/api/threads', () => HttpResponse.json({ threads: [thread] })),
    http.get('/api/threads/t1', () => HttpResponse.json(thread)),
    http.put('/api/orders/o1/steps/:step', async ({ request, params }) => {
      const body = (await request.json()) as { done: boolean }
      steps.push({ step: params.step, ...body })
      return HttpResponse.json(order({ checklist: { ...order().checklist, steps: [true, true, true, body.done] } }))
    }),
    http.post('/api/threads/t1/messages', async ({ request }) => {
      const { body } = (await request.json()) as { body: string }
      sent.push(body)
      return HttpResponse.json({ id: 'm2', authorId: 'b1', authorRole: 'buyer', body, createdAt: new Date().toISOString() }, { status: 201 })
    }),
    http.post('/api/threads/t1/messages/:mid/report', ({ params }) => {
      reports.push(String(params.mid))
      return new HttpResponse(null, { status: 204 })
    }),
  )
  return { steps, sent, reports }
}

function renderPage() {
  return renderWithProviders(
    <MemoryRouter>
      <DealPage auctionId="a1" />
    </MemoryRouter>,
  )
}

describe('DealPage', () => {
  it.each([
    ['refund_due', 'The platform fee (€438) is being refunded to you.'],
    ['refunded', 'The platform fee (€438) was refunded to you.'],
  ] as const)('tells the buyer of a closed deal about the fee: %s', async (status, text) => {
    serve(order({ status: 'cancelled', fee: { status, amount: 43_800, currency: 'EUR' }, contact: null }))
    renderPage()
    expect(await screen.findByText(text)).toBeInTheDocument()
  })

  it('shows the buyer’s page: price, contact, checklist; confirm waits for step 4', async () => {
    const api = serve(order())
    const { user } = renderPage()

    expect(await screen.findByRole('heading', { name: en['complete.wonTitle'] })).toBeInTheDocument()
    expect(screen.getByText('ion@example.md')).toBeInTheDocument()
    expect(screen.getByText('3 of 5')).toBeInTheDocument()
    const confirm = screen.getByRole('button', { name: en['complete.buyer.confirm'] })
    expect(confirm).toBeDisabled()

    await user.click(screen.getByRole('button', { name: new RegExp(en['complete.buyer.s4.title']) }))
    await waitFor(() => expect(api.steps).toEqual([{ step: '4', done: true }]))
    await waitFor(() => expect(confirm).toBeEnabled())
  })

  it('asks the buyer to pay the fee before the contacts show', async () => {
    // As the API sends it: no charge yet, so only the EUR quote.
    serve(order({ status: 'awaiting_fee', fee: { status: 'unpaid', quoteEur: 43_800 }, contact: null }))
    renderPage()
    expect(await screen.findByText('Platform fee: €438')).toBeInTheDocument()
    expect(screen.getByRole('button', { name: en['complete.fee.provider.maib'] })).toBeInTheDocument()
    expect(screen.queryByRole('link', { name: en['complete.call'] })).not.toBeInTheDocument()
  })

  it('shows the seller a waiting note while the buyer fee is unpaid', async () => {
    // The seller's order carries only the fee's status.
    serve(order({ role: 'seller', status: 'awaiting_fee', fee: { status: 'unpaid' }, contact: null }))
    renderPage()
    expect(await screen.findByRole('heading', { name: en['complete.soldTitle'] })).toBeInTheDocument()
    expect(screen.getByText(en['complete.fee.sellerWaits'])).toBeInTheDocument()
  })

  it('sends a message, reports the other side’s, and shows a live one', async () => {
    const api = serve(order())
    const { user } = renderPage()
    const list = await screen.findByRole('list', { name: en['complete.messages'] })

    await user.type(screen.getByLabelText(en['complete.writeMessage']), 'Tomorrow after 18:00')
    await user.click(screen.getByRole('button', { name: en['complete.send'] }))
    expect(await within(list).findByText('Tomorrow after 18:00')).toBeInTheDocument()
    expect(api.sent).toEqual(['Tomorrow after 18:00'])

    await user.click(within(list).getByRole('button', { name: en['complete.report'] }))
    expect(await within(list).findByText(en['complete.reported'])).toBeInTheDocument()
    expect(api.reports).toEqual(['m1'])

    await waitFor(() => expect(live.clients.size).toBeGreaterThan(0))
    live.broadcast(
      JSON.stringify({
        type: 'message', threadId: 't1', id: 'm3', authorId: 's1', authorRole: 'seller',
        body: 'Bring your ID for the contract.', createdAt: new Date().toISOString(),
      }),
    )
    expect(await within(list).findByText('Bring your ID for the contract.')).toBeInTheDocument()
    // Our own message came back over the socket too: shown once.
    live.broadcast(JSON.stringify({ type: 'message', threadId: 't1', id: 'm2', authorId: 'b1', authorRole: 'buyer', body: 'Tomorrow after 18:00', createdAt: new Date().toISOString() }))
    await waitFor(() => expect(within(list).getAllByText('Tomorrow after 18:00')).toHaveLength(1))
  })

  it('shows the negotiation when there is no order yet, and accepts the other side’s offer', async () => {
    const accepted: string[] = []
    serve(null, {
      auctionId: 'a1', listingId: 'l1', state: 'negotiation', role: 'seller', currency: 'EUR', price: 1_400_000,
      reserveMet: false, offer: { amount: 1_450_000, by: 'buyer' }, deadlineAt: '2026-12-13T21:14:00Z', sellerMustAccept: false,
    })
    server.use(
      http.post('/api/auctions/a1/deal/accept', () => {
        accepted.push('a1')
        return HttpResponse.json({})
      }),
    )
    const { user } = renderPage()

    expect(await screen.findByRole('heading', { name: en['deal.negotiationTitle'] })).toBeInTheDocument()
    expect(screen.getByText('€14,500')).toBeInTheDocument()
    await user.click(screen.getByRole('button', { name: en['deal.accept'] }))
    await waitFor(() => expect(accepted).toEqual(['a1']))
  })
})
