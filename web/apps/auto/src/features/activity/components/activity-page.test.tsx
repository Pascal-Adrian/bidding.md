import { describe, expect, it } from 'vitest'
import { screen, within } from '@testing-library/react'
import { http, HttpResponse } from 'msw'
import { MemoryRouter, Route, Routes } from 'react-router'
import en from '@/locales/en.json'
import { ActivityPage } from '@/features/activity/components/activity-page'
import type { ActivityTab, MyCar } from '@/features/activity/types/activity'
import { server } from '@/testing/mocks/server'
import { renderWithProviders } from '@/testing/test-utils'

const unsold: MyCar = {
  listingId: 'l1', auctionId: 'a1', title: '2016 VW Golf', highlights: '1.6 TDI', photoUrl: null, status: 'unsold',
  auctionState: 'unsold', startsAt: '2026-12-01T16:00:00Z', endsAt: '2026-12-08T16:00:00Z', currency: 'EUR',
  startPrice: 800_000, highBid: null, bidCount: 0, price: null, createdAt: '2026-11-30T10:00:00Z',
}

function renderPage(tab: ActivityTab) {
  server.use(
    http.get('/api/me/bids', () => HttpResponse.json({ bids: [] })),
    http.get('/api/me/cars', () => HttpResponse.json({ cars: [unsold] })),
    http.get('/api/me/watchlist', () => HttpResponse.json({ items: [], page: 1, pageSize: 24, total: 0 })),
  )
  return renderWithProviders(
    <MemoryRouter initialEntries={['/activity']}>
      <Routes>
        <Route path="/activity" element={<ActivityPage tab={tab} onTabChange={() => {}} />} />
        <Route path="/sell/:listingId" element={<p>sell form</p>} />
      </Routes>
    </MemoryRouter>,
  )
}

describe('ActivityPage', () => {
  it('shows the tabs with their counts and the empty bids list', async () => {
    renderPage('bids')
    expect(await screen.findByText(en['activity.empty.bids'])).toBeInTheDocument()
    expect(await screen.findByRole('tab', { name: new RegExp(`^${en['activity.tab.cars']}\\s*1$`) })).toBeInTheDocument()
  })

  it('relists an unsold car and opens the new draft in the sell form', async () => {
    const relisted: string[] = []
    server.use(
      http.post('/api/listings/:id/relist', ({ params }) => {
        relisted.push(String(params.id))
        return HttpResponse.json({ id: 'l2' }, { status: 201 })
      }),
    )
    const { user } = renderPage('cars')

    const row = (await screen.findByText('2016 VW Golf')).closest('li') as HTMLElement
    expect(within(row).getByText(en['activity.status.unsold'])).toBeInTheDocument()
    await user.click(within(row).getByRole('button', { name: en['activity.action.relist'] }))

    expect(await screen.findByText('sell form')).toBeInTheDocument()
    expect(relisted).toEqual(['l1'])
  })

  it('says so when the car can’t be relisted', async () => {
    server.use(
      http.post('/api/listings/:id/relist', () =>
        HttpResponse.json({ error: { code: 'not_relistable', message: 'no' } }, { status: 409 }),
      ),
    )
    const { user } = renderPage('cars')
    await user.click(await screen.findByRole('button', { name: en['activity.action.relist'] }))
    expect(await screen.findByRole('alert')).toHaveTextContent(en['activity.relistFailed'])
  })
})
