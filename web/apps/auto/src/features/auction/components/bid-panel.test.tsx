import { describe, expect, it } from 'vitest'
import { screen, waitFor } from '@testing-library/react'
import { http, HttpResponse } from 'msw'
import { MemoryRouter } from 'react-router'
import en from '@/locales/en.json'
import { BidPanel } from '@/features/auction/components/bid-panel'
import { auctionClock } from '@/features/auction/utils/clock'
import { auctionFixture, historyFixture } from '@/testing/mocks/auction'
import { server } from '@/testing/mocks/server'
import { renderWithProviders } from '@/testing/test-utils'

const rates = { mdlPerEur: 19.5, mdlPerUsd: 17.9 }

function renderPanel(props: { loginHref?: string; history?: ReturnType<typeof historyFixture> } = {}) {
  const auction = auctionFixture()
  return renderWithProviders(
    <MemoryRouter>
      <BidPanel
        auction={auction}
        history={props.history ?? historyFixture()}
        clock={auctionClock(auction, new Date())}
        rates={rates}
        loginHref={props.loginHref}
      />
    </MemoryRouter>,
  )
}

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

describe('BidPanel', () => {
  it('shows the live strip, the minimum and the step', () => {
    renderPanel()
    expect(screen.getByText(en['auction.currentBid'])).toBeInTheDocument()
    expect(screen.getByText('€14,600')).toBeInTheDocument()
    expect(screen.getByText('Minimum €14,700 · step €100')).toBeInTheDocument()
  })

  it('refuses an amount below the minimum without calling the API', async () => {
    const sent = recordBids()
    const { user } = renderPanel()

    await user.type(screen.getByLabelText(en['bid.yours']), '14,650')
    await user.click(screen.getByRole('button', { name: en['bid.place'] }))

    expect(screen.getByRole('alert')).toHaveTextContent('The minimum bid is €14,700.')
    expect(sent).toEqual([])
  })

  it('places the typed amount (with the lei approximation) and confirms it', async () => {
    const sent = recordBids()
    const { user } = renderPanel()

    await user.type(screen.getByLabelText(en['bid.yours']), '15000')
    expect(screen.getByText('≈ 292,500 MDL')).toBeInTheDocument()
    await user.click(screen.getByRole('button', { name: en['bid.place'] }))

    await waitFor(() => expect(sent).toEqual([{ amount: 1_500_000, currency: 'EUR' }]))
    expect(await screen.findByRole('status')).toHaveTextContent(en['bid.placed'])
    expect(screen.getByLabelText(en['bid.yours'])).toHaveValue('')
  })

  it('fills the input from the quick buttons: the current bid plus the step', async () => {
    const { user } = renderPanel()
    await user.click(screen.getByRole('button', { name: '+€500' }))
    expect(screen.getByLabelText(en['bid.yours'])).toHaveValue('15100')
  })

  it('shows the API refusal', async () => {
    recordBids(403, { error: { code: 'own_auction', message: 'own auction' } })
    const { user } = renderPanel()

    await user.type(screen.getByLabelText(en['bid.yours']), '14700')
    await user.click(screen.getByRole('button', { name: en['bid.place'] }))

    expect(await screen.findByRole('alert')).toHaveTextContent(en['bid.error.ownAuction'])
  })

  it('tells the viewer where they stand', () => {
    const lead = historyFixture()
    lead.highBid = { ...lead.highBid!, mine: true }
    lead.bids = [lead.highBid]
    renderPanel({ history: lead })
    expect(screen.getByText(en['auction.highestBidder'])).toBeInTheDocument()
  })

  it('offers a visitor the login page', () => {
    renderPanel({ loginHref: '/login?redirectTo=%2Fauctions%2Fa1' })
    expect(screen.getByRole('link', { name: en['bid.logIn'] })).toBeInTheDocument()
    expect(screen.queryByLabelText(en['bid.yours'])).not.toBeInTheDocument()
  })
})
