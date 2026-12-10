import { describe, expect, it } from 'vitest'
import { screen } from '@testing-library/react'
import { http, HttpResponse } from 'msw'
import { MemoryRouter } from 'react-router'
import en from '@/locales/en.json'
import { ListingGrid } from '@/features/search/components/listing-grid'
import type { SearchCard, SearchPage } from '@/features/search/types/search'
import { emptyFilters } from '@/features/search/utils/filters'
import { server } from '@/testing/mocks/server'
import { renderWithProviders } from '@/testing/test-utils'

function card(n: number): SearchCard {
  return {
    id: `id-${n}`,
    auctionId: `auction-${n}`,
    type: 'english_auction',
    title: `Car ${n}`,
    highlights: '',
    region: 'cahul',
    sector: '',
    photoUrl: null,
    status: 'upcoming',
    startsAt: null,
    endsAt: null,
    price: 900000,
    currency: 'EUR',
    priceEur: 900000,
    priceIsBid: false,
    noReserve: true,
  }
}

function renderGrid() {
  return renderWithProviders(
    <MemoryRouter>
      <ListingGrid tab="upcoming" filters={{ ...emptyFilters, make: 'Dacia' }} />
    </MemoryRouter>,
  )
}

describe('ListingGrid', () => {
  it('shows skeletons, then the cards, and loads the next page on "Show more"', async () => {
    const asked: string[] = []
    server.use(
      http.get('/api/search', ({ request }) => {
        const url = new URL(request.url)
        asked.push(url.search)
        const page = Number(url.searchParams.get('page'))
        const items = page === 1 ? Array.from({ length: 24 }, (_, i) => card(i)) : [card(24), card(25)]
        return HttpResponse.json<SearchPage>({ items, page, pageSize: 24, total: 26 })
      }),
    )
    const { user } = renderGrid()

    expect(screen.getByRole('status', { name: en['list.loading'] })).toBeInTheDocument()
    expect(await screen.findByText('Car 0')).toBeInTheDocument()
    expect(asked[0]).toBe('?status=upcoming&make=Dacia&page=1&pageSize=24')

    await user.click(screen.getByRole('button', { name: 'Show more · 24 of 26' }))
    expect(await screen.findByText('Car 25')).toBeInTheDocument()
    expect(asked[1]).toContain('page=2')
    expect(screen.queryByRole('button', { name: /Show more/ })).not.toBeInTheDocument()
    // The rates arrived, so the prices carry the lei amount.
    expect(screen.getAllByText('≈ 175,500 MDL')).toHaveLength(26)
  })

  it('says so when nothing matches', async () => {
    renderGrid()
    expect(await screen.findByText(en['list.empty'])).toBeInTheDocument()
  })

  it('offers a retry when the search fails', async () => {
    server.use(http.get('/api/search', () => HttpResponse.json({}, { status: 500 })))
    renderGrid()
    expect(await screen.findByRole('alert')).toHaveTextContent(en['list.error'])
    expect(screen.getByRole('button', { name: en['list.retry'] })).toBeInTheDocument()
  })
})
