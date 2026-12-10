import { describe, expect, it, vi } from 'vitest'
import { render, screen, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { MemoryRouter } from 'react-router'
import en from '@/locales/en.json'
import { ListingCard } from '@/features/search/components/listing-card'
import type { SearchCard } from '@/features/search/types/search'

const now = new Date('2026-12-10T12:00:00Z') // a Thursday
const rates = { mdlPerEur: 19.5, mdlPerUsd: 17.9 }

const live: SearchCard = {
  id: 'a1b2',
  auctionId: 'c3d4',
  type: 'reserve_auction',
  title: '2018 Volkswagen Passat B8 Variant',
  highlights: '2.0 TDI, DSG, full service history, one owner',
  region: 'chisinau',
  sector: 'botanica',
  photoUrl: '/media/listings/a1b2/main',
  status: 'live',
  startsAt: '2026-12-07T16:00:00Z',
  endsAt: '2026-12-13T16:00:00Z', // 3 days 4 h left
  price: 1460000,
  currency: 'EUR',
  priceEur: 1460000,
  priceIsBid: true,
  noReserve: false,
}

const variants: { name: string; card: SearchCard; timer: string; tone: 'urgent' | 'dark'; price: string }[] = [
  { name: 'live, days left', card: live, timer: '3 days', tone: 'dark', price: '€14,600' },
  {
    name: 'ending soon',
    card: { ...live, status: 'ending_today', endsAt: '2026-12-10T12:14:32Z' },
    timer: '00:14:32',
    tone: 'urgent',
    price: '€14,600',
  },
  {
    name: 'upcoming',
    // Monday 18:00 in Chișinău (UTC+2 in winter); the badge shows the start price.
    card: { ...live, status: 'upcoming', startsAt: '2026-12-14T16:00:00Z', endsAt: '2026-12-21T16:00:00Z', priceEur: 1200000, priceIsBid: false },
    timer: 'Mon 18:00',
    tone: 'dark',
    price: '€12,000',
  },
  {
    name: 'approved, not scheduled yet',
    card: { ...live, status: 'upcoming', startsAt: null, endsAt: null, priceIsBid: false },
    timer: en['timer.soon'],
    tone: 'dark',
    price: '€14,600',
  },
]

function renderCard(props: Partial<Parameters<typeof ListingCard>[0]> = {}) {
  render(
    <MemoryRouter>
      <ListingCard card={live} now={now} rates={rates} {...props} />
    </MemoryRouter>,
  )
}

describe('ListingCard', () => {
  it.each(variants)('$name: timer "$timer" ($tone), price $price', ({ card, timer, tone, price }) => {
    renderCard({ card })

    const badge = screen.getByText(timer).closest('[data-tone]')
    expect(badge).toHaveAttribute('data-tone', tone)
    expect(screen.getByText(price)).toBeInTheDocument()
  })

  it('shows the lei conversion on the same badge', () => {
    renderCard()
    const badge = screen.getByText('€14,600').parentElement!
    expect(within(badge).getByText('≈ 284,700 MDL')).toBeInTheDocument()
  })

  it('shows EUR only while the rates are missing', () => {
    renderCard({ rates: undefined })
    expect(screen.getByText('€14,600')).toBeInTheDocument()
    expect(screen.queryByText(/MDL/)).not.toBeInTheDocument()
  })

  it('tags no-reserve auctions only', () => {
    renderCard({ card: { ...live, type: 'english_auction', noReserve: true } })
    expect(screen.getByText(en['card.noReserve'])).toBeInTheDocument()
  })

  it('has no tag on a reserve auction', () => {
    renderCard()
    expect(screen.queryByText(en['card.noReserve'])).not.toBeInTheDocument()
  })

  it('links photo and text to the auction and shows highlights and location', () => {
    renderCard()
    for (const link of screen.getAllByRole('link', { hidden: true })) {
      expect(link).toHaveAttribute('href', '/auctions/c3d4')
    }
    expect(screen.getByText(live.highlights)).toBeInTheDocument()
    expect(screen.getByText('Chișinău, Botanica')).toBeInTheDocument()
  })

  it('has no links while the auction does not exist yet', () => {
    renderCard({ card: { ...live, auctionId: null } })
    expect(screen.queryAllByRole('link', { hidden: true })).toHaveLength(0)
    expect(screen.getByText(live.title)).toBeInTheDocument()
  })

  it('hides the watch button without a handler', () => {
    renderCard()
    expect(screen.queryByRole('button', { name: en['card.watch'] })).not.toBeInTheDocument()
  })

  it('toggles watching through the handler', async () => {
    const onToggleWatch = vi.fn()
    renderCard({ watched: true, onToggleWatch })

    const heart = screen.getByRole('button', { name: en['card.watch'] })
    expect(heart).toHaveAttribute('aria-pressed', 'true')
    await userEvent.setup().click(heart)
    expect(onToggleWatch).toHaveBeenCalledOnce()
  })
})
