import { describe, expect, it } from 'vitest'
import { screen, waitFor } from '@testing-library/react'
import { http, HttpResponse } from 'msw'
import { MemoryRouter } from 'react-router'
import en from '@/locales/en.json'
import { BidSheet } from '@/features/auction/components/bid-sheet'
import { auctionClock } from '@/features/auction/utils/clock'
import { auctionFixture, historyFixture } from '@/testing/mocks/auction'
import { server } from '@/testing/mocks/server'
import { renderWithProviders } from '@/testing/test-utils'

const rates = { mdlPerEur: 19.5, mdlPerUsd: 17.9 }

function renderSheet(props: { loginHref?: string } = {}) {
  const auction = auctionFixture()
  return renderWithProviders(
    <MemoryRouter>
      <BidSheet auction={auction} history={historyFixture()} clock={auctionClock(auction, new Date())} rates={rates} {...props} />
    </MemoryRouter>,
  )
}

// Records the bodies POSTed to the bids endpoint.
function recordBids(status = 201, body: object = {}) {
  const sent: unknown[] = []
  server.use(
    http.post('/api/auctions/a1/bids', async ({ request }) => {
      sent.push(await request.json())
      return HttpResponse.json(status === 201 ? { id: 'b2', amount: 0, currency: 'EUR', placedAt: '' } : body, { status })
    }),
  )
  return sent
}

describe('BidSheet', () => {
  it('shows the minimum in the bar, steps by €100 from it and confirms the amount', async () => {
    const sent = recordBids()
    const { user } = renderSheet()

    expect(screen.getByText('€14,700')).toBeInTheDocument() // the bar: minimum bid
    await user.click(screen.getByRole('button', { name: en['bid.place'] }))

    const decrease = screen.getByRole('button', { name: 'Lower the bid by €100' })
    expect(decrease).toBeDisabled() // never below the minimum
    await user.click(screen.getByRole('button', { name: 'Raise the bid by €100' }))
    await user.click(screen.getByRole('button', { name: '+€250' }))
    expect(screen.getByRole('status', { name: en['bid.yours'] })).toHaveTextContent('€15,050≈ 293,500 MDL')

    await user.click(decrease)
    await user.click(screen.getByRole('button', { name: 'Confirm €14,950' }))

    await waitFor(() => expect(sent).toEqual([{ amount: 1_495_000, currency: 'EUR' }]))
    // Accepted: the sheet closes.
    await waitFor(() => expect(screen.queryByRole('dialog')).not.toBeInTheDocument())
  })

  it('keeps the sheet open with the reason when the bid is refused', async () => {
    recordBids(409, { error: { code: 'below_minimum', message: 'the bid is below the minimum: at least 14800.00 EUR' } })
    const { user } = renderSheet()

    await user.click(screen.getByRole('button', { name: en['bid.place'] }))
    await user.click(screen.getByRole('button', { name: 'Confirm €14,700' }))

    expect(await screen.findByRole('alert')).toHaveTextContent(en['bid.error.belowMinimum'])
    expect(screen.getByRole('dialog')).toBeInTheDocument()
  })

  it('says why a verified account is needed', async () => {
    recordBids(403, { error: { code: 'verification_required', message: 'verify first' } })
    const { user } = renderSheet()

    await user.click(screen.getByRole('button', { name: en['bid.place'] }))
    await user.click(screen.getByRole('button', { name: 'Confirm €14,700' }))

    expect(await screen.findByRole('alert')).toHaveTextContent(en['bid.error.verificationRequired'])
  })

  it('sends a visitor to log in instead', () => {
    renderSheet({ loginHref: '/login?redirectTo=%2Fauctions%2Fa1' })
    expect(screen.getByRole('link', { name: en['bid.logIn'] })).toHaveAttribute('href', '/login?redirectTo=%2Fauctions%2Fa1')
    expect(screen.queryByRole('button', { name: en['bid.place'] })).not.toBeInTheDocument()
  })
})
