import { describe, expect, it } from 'vitest'
import { screen, waitFor, within } from '@testing-library/react'
import { http, HttpResponse } from 'msw'
import { MemoryRouter } from 'react-router'
import en from '@/locales/en.json'
import { AuctionPage } from '@/features/auction/components/auction-page'
import { auctionFixture } from '@/testing/mocks/auction'
import { live } from '@/testing/mocks/handlers'
import { server } from '@/testing/mocks/server'
import { renderWithProviders } from '@/testing/test-utils'

function renderPage() {
  return renderWithProviders(
    <MemoryRouter>
      <AuctionPage auctionId="a1" />
    </MemoryRouter>,
  )
}

// The phone live strip is the first timer; the panel (tablet/desktop) repeats it.
const firstTimer = () => screen.getAllByRole('timer')[0]

describe('AuctionPage', () => {
  it('shows the auction: status line, title, specs, seller and bids', async () => {
    renderPage()
    expect(await screen.findByRole('heading', { level: 1, name: '2018 Volkswagen Passat B8 Variant' })).toBeInTheDocument()
    expect(screen.getByText(en['auction.reserveNotMet'])).toBeInTheDocument()
    expect(screen.getByText('Chișinău, Botanica')).toBeInTheDocument()
    expect(screen.getByText('1,968 cc, 150 hp, Diesel')).toBeInTheDocument()
    expect(screen.getByText('WVWZZZ3CZJE••••••')).toBeInTheDocument()
    expect(screen.getByText(/phone and email verified/)).toBeInTheDocument()
    expect(await screen.findByText('Bidder 1')).toBeInTheDocument()
  })

  it('follows a live bid and the anti-sniping extension over the socket', async () => {
    // Two minutes left; the bid moves the end two minutes later.
    const endsAt = new Date(Date.now() + 2 * 60_000)
    server.use(http.get('/api/auctions/a1', () => HttpResponse.json(auctionFixture({ endsAt: endsAt.toISOString() }))))
    renderPage()

    await waitFor(() => expect(firstTimer()).toHaveTextContent(/^0[12]:\d\d$/))
    // Wait for the subscription, then push a bid like the server does.
    await waitFor(() => expect(live.clients.size).toBeGreaterThan(0))
    const later = new Date(endsAt.getTime() + 2 * 60_000)
    // The page refetches after a bid (counts, reserve); answer like the server would by then.
    server.use(
      http.get('/api/auctions/a1', () =>
        HttpResponse.json(auctionFixture({ endsAt: later.toISOString(), highBid: 1_490_000, bidCount: 2 })),
      ),
    )
    live.broadcast(
      JSON.stringify({
        type: 'bid_placed',
        auctionId: 'a1',
        bidId: 'b9',
        amount: 1_490_000,
        currency: 'EUR',
        placedAt: new Date().toISOString(),
        endsAt: later.toISOString(),
      }),
    )

    await waitFor(() => expect(firstTimer()).toHaveTextContent(/^0[34]:\d\d$/))
    expect(within(firstTimer().parentElement!.parentElement!).getByText('€14,900')).toBeInTheDocument()
  })

  it('shows the lower price after a retraction', async () => {
    renderPage()
    await screen.findByRole('heading', { level: 1 })
    await waitFor(() => expect(live.clients.size).toBeGreaterThan(0))

    server.use(http.get('/api/auctions/a1', () => HttpResponse.json(auctionFixture({ highBid: 1_310_000, bidCount: 1 }))))
    live.broadcast(
      JSON.stringify({ type: 'bid_retracted', auctionId: 'a1', bidId: 'b9', retractedAt: new Date().toISOString() }),
    )

    expect((await screen.findAllByText('€13,100')).length).toBeGreaterThan(0)
  })

  it('shows the end when the server says so', async () => {
    renderPage()
    await screen.findByRole('heading', { level: 1 })
    await waitFor(() => expect(live.clients.size).toBeGreaterThan(0))

    // The refetch after the end returns the ended auction, like the server would.
    server.use(
      http.get('/api/auctions/a1', () =>
        HttpResponse.json(auctionFixture({ phase: 'ended', highBid: 1_500_000, reserveMet: true })),
      ),
    )
    live.broadcast(
      JSON.stringify({
        type: 'auction_ended',
        auctionId: 'a1',
        endedAt: new Date().toISOString(),
        highBid: 1_500_000,
        reserveMet: true,
        boughtNow: false,
      }),
    )

    expect(await screen.findByText(en['auction.ended'])).toBeInTheDocument()
    expect(screen.getByText(en['auction.reserveMet'])).toBeInTheDocument()
    expect(screen.getAllByText(en['auction.finalBid']).length).toBeGreaterThan(0)
    // Both the phone bar and the panel stop taking bids.
    for (const button of screen.getAllByRole('button', { name: en['bid.place'] })) {
      expect(button).toBeDisabled()
    }
  })

  it('says when the auction does not exist', async () => {
    server.use(
      http.get('/api/auctions/a1', () =>
        HttpResponse.json({ error: { code: 'auction_not_found', message: 'auction not found' } }, { status: 404 }),
      ),
    )
    renderPage()
    expect(await screen.findByRole('alert')).toHaveTextContent(en['auction.notFound'])
  })
})
