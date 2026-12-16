import { describe, expect, it } from 'vitest'
import { screen } from '@testing-library/react'
import { http, HttpResponse } from 'msw'
import { MemoryRouter, Route, Routes } from 'react-router'
import en from '@/locales/en.json'
import { BuyNow } from '@/features/auction/components/buy-now'
import type { AuctionView } from '@/features/auction/types/auction'
import { auctionClock } from '@/features/auction/utils/clock'
import { auctionFixture } from '@/testing/mocks/auction'
import { server } from '@/testing/mocks/server'
import { renderWithProviders } from '@/testing/test-utils'

const BUTTON = 'Buy now for €18,000'

function renderBuyNow(overrides: Partial<AuctionView> = {}, loginHref?: string) {
  const auction = auctionFixture({ type: 'buy_it_now', buyNowPrice: 1_800_000, highBid: null, bidCount: 0, ...overrides })
  return renderWithProviders(
    <MemoryRouter initialEntries={['/auctions/a1']}>
      <Routes>
        <Route path="/auctions/a1" element={<BuyNow auction={auction} clock={auctionClock(auction, new Date())} loginHref={loginHref} />} />
        <Route path="/deals/a1" element={<p>deal page</p>} />
      </Routes>
    </MemoryRouter>,
  )
}

describe('BuyNow', () => {
  it('buys only after the confirmation, then opens the deal', async () => {
    let purchases = 0
    server.use(
      http.post('/api/auctions/a1/buy-now', () => {
        purchases++
        return HttpResponse.json({ id: 'b1', amount: 1_800_000, currency: 'EUR', placedAt: '' }, { status: 201 })
      }),
    )
    const { user } = renderBuyNow()

    await user.click(screen.getByRole('button', { name: BUTTON }))
    expect(purchases).toBe(0)
    await user.click(screen.getByRole('button', { name: en['buyNow.confirm'] }))

    expect(await screen.findByText('deal page')).toBeInTheDocument()
    expect(purchases).toBe(1)
  })

  it('explains a refusal', async () => {
    server.use(
      http.post('/api/auctions/a1/buy-now', () =>
        HttpResponse.json({ error: { code: 'buy_now_closed', message: '' } }, { status: 409 }),
      ),
    )
    const { user } = renderBuyNow()
    await user.click(screen.getByRole('button', { name: BUTTON }))
    await user.click(screen.getByRole('button', { name: en['buyNow.confirm'] }))
    expect(await screen.findByRole('alert')).toHaveTextContent(en['buyNow.error.closed'])
  })

  it.each([
    ['there is no buy-now price', { buyNowPrice: null }],
    ['someone has bid', { highBid: 1_460_000 }],
    ['the auction is over', { phase: 'ended' as const }],
  ])('shows nothing when %s', (_name, overrides) => {
    renderBuyNow(overrides)
    expect(screen.queryByRole('button')).not.toBeInTheDocument()
  })

  it('sends a visitor to the login page', () => {
    renderBuyNow({}, '/login')
    expect(screen.getByRole('link', { name: BUTTON })).toHaveAttribute('href', '/login')
  })
})
