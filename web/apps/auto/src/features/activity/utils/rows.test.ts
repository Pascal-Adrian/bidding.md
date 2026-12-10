import { describe, expect, it } from 'vitest'
import en from '@/locales/en.json'
import type { MyBid, MyCar } from '@/features/activity/types/activity'
import { bidRow, carRow } from '@/features/activity/utils/rows'

const now = new Date('2026-12-10T12:00:00Z')

function bid(over: Partial<MyBid>): MyBid {
  return {
    auctionId: 'a1', listingId: 'l1', title: '2018 VW Passat', highlights: '2.0 TDI', photoUrl: null,
    state: 'active', status: 'winning', startsAt: '2026-12-09T16:00:00Z', endsAt: '2026-12-10T14:00:00Z',
    currency: 'EUR', myBid: 1_500_000, highBid: 1_500_000, price: null, lastBidAt: '2026-12-10T11:00:00Z',
    ...over,
  }
}

function car(over: Partial<MyCar>): MyCar {
  return {
    listingId: 'l1', auctionId: 'a1', title: '2018 VW Passat', highlights: '2.0 TDI', photoUrl: null,
    status: 'live', auctionState: 'active', startsAt: '2026-12-09T16:00:00Z', endsAt: '2026-12-10T14:00:00Z',
    currency: 'EUR', startPrice: 1_000_000, highBid: null, bidCount: 0, price: null, createdAt: '2026-12-01T10:00:00Z',
    ...over,
  }
}

describe('bidRow', () => {
  it('winning: soft chip, timer, my bid, no action', () => {
    const r = bidRow(bid({}), now)
    expect(r.chip).toEqual({ label: 'activity.status.winning', kind: 'soft' })
    expect(r.timer).toBe('02:00:00')
    expect(r.amount).toBe('€15,000')
    expect(r.action).toBeUndefined()
  })

  it('outbid: dark chip, the high bid, "Bid again" to the auction', () => {
    const r = bidRow(bid({ status: 'outbid', highBid: 1_560_000 }), now)
    expect(r.chip.kind).toBe('dark')
    expect(r.amount).toBe('€15,600')
    expect(r.amountLabel).toBe('Your bid €15,000')
    expect(r.action).toEqual({ kind: 'link', label: 'activity.action.bidAgain', to: '/auctions/a1', primary: true })
  })

  it('won: solid accent, the final price, "Complete" to the deal page', () => {
    const r = bidRow(bid({ status: 'won', state: 'awaiting_completion', price: 1_520_000 }), now)
    expect(r.chip.kind).toBe('accent')
    expect(r.timer).toBeUndefined()
    expect(r.amount).toBe('€15,200')
    expect(r.action).toMatchObject({ label: 'activity.action.complete', to: '/deals/a1' })
  })

  it('lost: neutral chip, no action', () => {
    const r = bidRow(bid({ status: 'lost', state: 'sold' }), now)
    expect(r.chip).toEqual({ label: 'activity.status.lost', kind: 'neutral' })
    expect(r.action).toBeUndefined()
  })
})

describe('carRow', () => {
  it.each([
    ['draft', 'activity.action.continue', '/sell/l1'],
    ['needs_changes', 'activity.action.fix', '/sell/l1'],
    ['deal', 'activity.action.seeSteps', '/deals/a1'],
    ['sold', 'activity.action.seeSteps', '/deals/a1'],
  ] as const)('%s → %s', (status, label, to) => {
    expect(carRow(car({ status }), now).action).toMatchObject({ kind: 'link', label, to })
  })

  it('unsold → Relist (Prototype clone)', () => {
    expect(carRow(car({ status: 'unsold' }), now).action).toEqual({ kind: 'relist', label: 'activity.action.relist', listingId: 'l1' })
  })

  it('needs changes shows the moderator’s reason', () => {
    expect(carRow(car({ status: 'needs_changes', rejectionReason: 'Add a photo of the dashboard' }), now).sub).toBe(
      'Add a photo of the dashboard',
    )
  })

  it('live shows the high bid and the bid count', () => {
    const r = carRow(car({ highBid: 1_200_000, bidCount: 3 }), now)
    expect(r.amount).toBe('€12,000')
    expect(r.amountLabel).toBe('High bid · 3 bids')
    expect(en['activity.status.live']).toBe('Live')
  })
})
