import { beforeEach, describe, expect, it, vi } from 'vitest'
import { screen, waitFor, within } from '@testing-library/react'
import { http, HttpResponse } from 'msw'
import { MemoryRouter, Route, Routes, useLocation } from 'react-router'
import en from '@/locales/en.json'
import { SellPage } from '@/features/sell-car/components/sell-page'
import type { CarListing, CarListingRequest, ListingPhoto } from '@/features/sell-car/types/listing'
import { server } from '@/testing/mocks/server'
import { renderWithProviders } from '@/testing/test-utils'

// A tiny listings backend: what the form sent, and the photos it uploaded.
type Fake = { listing?: CarListing; requests: CarListingRequest[]; submitted: boolean }

function fakeBackend(fake: Fake, submitError?: { status: number; code: string }) {
  const photo = (n: number): ListingPhoto => ({ id: `p${n}`, url: `/media/p${n}.jpg`, position: n, width: 1600, height: 1200 })
  const store = (body: CarListingRequest, id = 'l1'): CarListing => ({
    id,
    status: 'draft',
    type: body.type,
    title: `${body.year} ${body.make} ${body.model}`,
    description: body.description,
    currency: body.currency,
    startPrice: body.startPrice,
    reservePrice: body.reservePrice,
    createdAt: '2026-12-10T10:00:00Z',
    startsAt: body.startsAt,
    endsAt: body.endsAt,
    car: { ...body },
    photos: fake.listing?.photos ?? [],
  })
  server.use(
    http.post('/api/listings/vin', () =>
      HttpResponse.json({
        vin: 'WVWZZZ3CZJE123456',
        filled: ['make', 'model', 'year', 'fuel', 'gearbox', 'drivetrain', 'body', 'engineCc', 'powerHp'],
        make: 'Volkswagen',
        model: 'Passat B8 Variant',
        year: 2018,
        fuel: 'diesel',
        gearbox: 'automatic',
        drivetrain: 'fwd',
        body: 'wagon',
        engineCc: 1968,
        powerHp: 150,
      }),
    ),
    http.post('/api/listings', async ({ request }) => {
      const body = (await request.json()) as CarListingRequest
      fake.requests.push(body)
      fake.listing = store(body)
      return HttpResponse.json(fake.listing, { status: 201 })
    }),
    http.put('/api/listings/:id', async ({ request }) => {
      const body = (await request.json()) as CarListingRequest
      fake.requests.push(body)
      fake.listing = store(body)
      return HttpResponse.json(fake.listing)
    }),
    http.get('/api/listings/:id', () =>
      fake.listing ? HttpResponse.json(fake.listing) : HttpResponse.json({ error: { code: 'not_found' } }, { status: 404 }),
    ),
    http.post('/api/listings/:id/photos', () => {
      const p = photo(fake.listing!.photos.length)
      fake.listing = { ...fake.listing!, photos: [...fake.listing!.photos, p] }
      return HttpResponse.json(p, { status: 201 })
    }),
    http.put('/api/listings/:id/photos/order', async ({ request }) => {
      const { photoIds } = (await request.json()) as { photoIds: string[] }
      const photos = photoIds.map((id, position) => ({ ...fake.listing!.photos.find((p) => p.id === id)!, position }))
      fake.listing = { ...fake.listing!, photos }
      return HttpResponse.json({ photos })
    }),
    http.post('/api/listings/:id/submit', () => {
      if (submitError) {
        return HttpResponse.json({ error: { code: submitError.code, message: 'refused' } }, { status: submitError.status })
      }
      fake.submitted = true
      // Like the API: the listing is in review now, and the refetch after the submit says so.
      fake.listing = { ...fake.listing!, status: 'pending_review' }
      return HttpResponse.json({ id: 'l1', status: 'pending_review' })
    }),
  )
}

function Where() {
  return <span data-testid="path">{useLocation().pathname}</span>
}

function renderSell(path = '/sell') {
  return renderWithProviders(
    <MemoryRouter initialEntries={[path]}>
      <Routes>
        <Route path="/sell/:listingId?" element={<SellRouteForTest />} />
      </Routes>
      <Where />
    </MemoryRouter>,
  )
}

function SellRouteForTest() {
  const id = useLocation().pathname.split('/')[2]
  return <SellPage listingId={id} />
}

const files = (n: number) => Array.from({ length: n }, (_, i) => new File(['x'], `car-${i}.jpg`, { type: 'image/jpeg' }))

const draft = (photos: number): CarListing => ({
  id: 'l1',
  status: 'draft',
  type: 'english_auction',
  title: '2018 Volkswagen Passat B8 Variant',
  description: '',
  currency: 'EUR',
  startPrice: 1200000,
  createdAt: '2026-12-01T10:00:00Z',
  startsAt: '2026-12-02T16:00:00Z',
  endsAt: '2026-12-12T16:00:00Z',
  car: {
    make: 'Volkswagen',
    model: 'Passat B8 Variant',
    year: 2018,
    mileageKm: 148000,
    fuel: 'diesel',
    gearbox: 'automatic',
    drivetrain: 'fwd',
    body: 'wagon',
    engineCc: 1968,
    powerHp: 150,
    color: 'grey',
    vin: 'WVWZZZ3CZJE123456',
    steering: 'left',
    region: 'chisinau',
    sector: 'botanica',
    highlights: 'One owner',
  },
  photos: Array.from({ length: photos }, (_, i) => ({ id: `p${i}`, url: `/media/p${i}.jpg`, position: i, width: 1600, height: 1200 })),
})

beforeEach(() => {
  window.scrollTo = vi.fn() as typeof window.scrollTo // jsdom has no scrolling
})

describe('SellPage', () => {
  it('goes from the VIN to "sent for review": autofill, price, photos, submit', async () => {
    const fake: Fake = { requests: [], submitted: false }
    fakeBackend(fake)
    const { user } = renderSell()

    // Step 1: no draft can be saved before there is a price.
    expect(screen.queryByRole('button', { name: en['sell.saveDraft'] })).not.toBeInTheDocument()
    const next = () => screen.getByRole('button', { name: en['sell.continue'] })
    expect(next()).toBeDisabled()

    await user.type(screen.getByLabelText(en['sell.vinLabel']), 'wvwzzz3czje123456')
    await user.click(screen.getByRole('button', { name: en['sell.autofill'] }))
    expect(await screen.findByText('We filled in 9 fields from the VIN. Please check them.')).toBeInTheDocument()
    expect(screen.getByLabelText(en['sell.field.make'])).toHaveValue('Volkswagen')
    expect(screen.getByLabelText(en['sell.field.engine'])).toHaveValue('1968')

    await user.type(screen.getByLabelText(en['sell.field.mileage']), '148,000')
    await user.selectOptions(screen.getByLabelText(en['sell.field.color']), 'grey')
    await user.selectOptions(screen.getByLabelText(en['sell.field.region']), 'chisinau')
    // Chișinău needs a sector.
    await waitFor(() => expect(next()).toBeDisabled())
    await user.selectOptions(screen.getByLabelText(en['sell.field.sector']), 'botanica')
    await user.type(screen.getByLabelText(en['sell.highlights']), '2.0 TDI, DSG, one owner')
    await waitFor(() => expect(next()).toBeEnabled())
    await user.click(next())

    // Step 2: a reserve below the start price is refused before anything is sent.
    expect(await screen.findByRole('heading', { name: en['sell.price.title'] })).toBeInTheDocument()
    await user.type(screen.getByLabelText(en['sell.startPrice']), '12000')
    await user.click(screen.getByRole('tab', { name: en['sell.withReserve'] }))
    await user.type(screen.getByLabelText(en['sell.reservePrice']), '9000')
    expect(await screen.findByText(en['sell.error.reserveAbove'])).toBeInTheDocument()
    expect(next()).toBeDisabled()
    await user.clear(screen.getByLabelText(en['sell.reservePrice']))
    await user.type(screen.getByLabelText(en['sell.reservePrice']), '16,000')
    await user.click(screen.getByRole('tab', { name: '10 days' }))
    await waitFor(() => expect(next()).toBeEnabled())
    await user.click(next())

    // The draft is created with the whole listing, and the URL now points at it.
    await screen.findByRole('heading', { name: en['sell.photos.title'] })
    expect(fake.requests).toHaveLength(1)
    const sent = fake.requests[0]
    expect(sent).toMatchObject({
      type: 'reserve_auction',
      currency: 'EUR',
      startPrice: 1200000,
      reservePrice: 1600000,
      vin: 'WVWZZZ3CZJE123456',
      make: 'Volkswagen',
      mileageKm: 148000,
      engineCc: 1968,
      region: 'chisinau',
      sector: 'botanica',
    })
    expect((Date.parse(sent.endsAt) - Date.parse(sent.startsAt)) / 86_400_000).toBeCloseTo(10, 0)
    expect(screen.getByTestId('path')).toHaveTextContent('/sell/l1')

    // Step 3: five photos unlock Continue; the star makes the third one the main photo.
    expect(screen.getByText('0 / min. 5')).toBeInTheDocument()
    await user.upload(screen.getByTestId('photo-input'), files(5))
    expect(await screen.findByText('5 / min. 5')).toBeInTheDocument()
    await user.click(screen.getByRole('button', { name: 'Make photo 3 the main photo' }))
    await waitFor(() => expect(screen.getByAltText('Photo 1')).toHaveAttribute('src', '/media/p2.jpg'))
    await user.click(next())

    // Step 4: the summary, then the obligation checkbox before submitting.
    expect(await screen.findByRole('heading', { name: en['sell.review.title'] })).toBeInTheDocument()
    expect(screen.getByText('€16,000 (hidden)')).toBeInTheDocument()
    expect(screen.getByText('5 photos')).toBeInTheDocument()
    const submit = screen.getByRole('button', { name: en['sell.submitForReview'] })
    expect(submit).toBeDisabled()
    await user.click(screen.getByRole('checkbox', { name: en['sell.confirmReserve'] }))
    await waitFor(() => expect(submit).toBeEnabled())
    await user.click(submit)

    expect(await screen.findByRole('heading', { name: en['sell.sentForReview'] })).toBeInTheDocument()
    expect(fake.submitted).toBe(true)
  })

  it('continues a saved draft at the photos step and saves it again', async () => {
    const fake: Fake = { listing: draft(2), requests: [], submitted: false }
    fakeBackend(fake)
    const { user } = renderSell('/sell/l1')

    expect(await screen.findByRole('heading', { name: en['sell.photos.title'] })).toBeInTheDocument()
    expect(screen.getByText('2 / min. 5')).toBeInTheDocument()
    expect(screen.getByRole('button', { name: en['sell.continue'] })).toBeDisabled()

    // Back to the price: the stored values are in the form; Save draft stores them with a fresh window.
    await user.click(screen.getByRole('button', { name: en['sell.back'] }))
    expect(screen.getByLabelText(en['sell.startPrice'])).toHaveValue('12,000')
    expect(screen.getByRole('tab', { name: '10 days' })).toHaveAttribute('aria-selected', 'true')
    await user.click(screen.getByRole('button', { name: en['sell.saveDraft'] }))
    expect(await screen.findByText(en['sell.draftSaved'])).toBeInTheDocument()
    expect(fake.requests).toHaveLength(1)
    expect(fake.requests[0]).toMatchObject({ type: 'english_auction', startPrice: 1200000 })
    expect(fake.requests[0]).not.toHaveProperty('reservePrice')
    expect(Date.parse(fake.requests[0].startsAt)).toBeGreaterThan(Date.now())
  })

  it('says why a submit was refused', async () => {
    fakeBackend({ listing: draft(5), requests: [], submitted: false }, { status: 403, code: 'verification_required' })
    const { user } = renderSell('/sell/l1')

    await screen.findByRole('heading', { name: en['sell.review.title'] })
    await user.click(screen.getByRole('checkbox', { name: en['sell.confirmNoReserve'] }))
    await user.click(screen.getByRole('button', { name: en['sell.submitForReview'] }))
    expect(await screen.findByRole('alert')).toHaveTextContent(en['sell.error.verification'])
    expect(screen.queryByRole('heading', { name: en['sell.sentForReview'] })).not.toBeInTheDocument()
  })

  it('jumps back to a step from the summary', async () => {
    fakeBackend({ listing: draft(5), requests: [], submitted: false })
    const { user } = renderSell('/sell/l1')

    await screen.findByRole('heading', { name: en['sell.review.title'] })
    const carRow = screen.getByText(en['sell.summary.car']).closest('div')!
    expect(within(carRow).getByText('2018 Volkswagen Passat B8 Variant')).toBeInTheDocument()
    await user.click(screen.getByRole('button', { name: 'Edit Car' }))
    expect(await screen.findByRole('heading', { name: en['sell.car.title'] })).toBeInTheDocument()
    expect(screen.getByLabelText(en['sell.field.sector'])).toHaveValue('botanica')
  })

  it('does not reopen a listing that is in review', async () => {
    fakeBackend({ listing: { ...draft(5), status: 'pending_review' }, requests: [], submitted: false })
    renderSell('/sell/l1')
    expect(await screen.findByRole('alert')).toHaveTextContent(en['sell.inReview'])
  })
})
