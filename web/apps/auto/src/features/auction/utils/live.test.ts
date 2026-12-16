import { describe, expect, it } from 'vitest'
import { applyLiveMessage } from '@/features/auction/utils/live'
import { auctionFixture } from '@/testing/mocks/auction'

const endsAt = '2026-12-10T18:00:00.000Z'

describe('applyLiveMessage', () => {
  it('takes a bid: high bid, count and the anti-sniping end', () => {
    const auction = auctionFixture({ endsAt })
    const changed = applyLiveMessage(auction, {
      type: 'bid_placed',
      auctionId: 'a1',
      bidId: 'b2',
      amount: 1_480_000,
      currency: 'EUR',
      placedAt: '2026-12-10T17:59:00Z',
      endsAt: '2026-12-10T18:02:00.000Z',
    })
    expect(changed).toBe(true)
    expect(auction).toMatchObject({ highBid: 1_480_000, bidCount: 2, endsAt: '2026-12-10T18:02:00.000Z' })
  })

  it('moves the end on an extension, but never back', () => {
    const auction = auctionFixture({ endsAt })
    applyLiveMessage(auction, { type: 'auction_extended', auctionId: 'a1', endsAt: '2026-12-10T18:04:00.000Z' })
    applyLiveMessage(auction, { type: 'auction_extended', auctionId: 'a1', endsAt: '2026-12-10T18:02:00.000Z' })
    expect(auction.endsAt).toBe('2026-12-10T18:04:00.000Z')
  })

  it('treats auction_ended as final and ignores later bids', () => {
    const auction = auctionFixture({ endsAt })
    applyLiveMessage(auction, {
      type: 'auction_ended',
      auctionId: 'a1',
      endedAt: endsAt,
      highBid: 1_500_000,
      reserveMet: true,
      boughtNow: false,
    })
    const changed = applyLiveMessage(auction, {
      type: 'bid_placed',
      auctionId: 'a1',
      bidId: 'late',
      amount: 1_600_000,
      currency: 'EUR',
      placedAt: endsAt,
      endsAt,
    })
    expect(changed).toBe(false)
    expect(auction).toMatchObject({ phase: 'ended', highBid: 1_500_000, reserveMet: true })
  })

  it('opens the bidding on auction_started', () => {
    const auction = auctionFixture({ phase: 'upcoming', endsAt, highBid: null, bidCount: 0 })
    expect(applyLiveMessage(auction, { type: 'auction_started', auctionId: 'a1', endsAt })).toBe(false)
    expect(auction).toMatchObject({ phase: 'live', endsAt })
  })

  it('asks for a refetch on a retraction, without guessing the price', () => {
    const auction = auctionFixture({ endsAt, highBid: 1_480_000, bidCount: 2 })
    const changed = applyLiveMessage(auction, {
      type: 'bid_retracted',
      auctionId: 'a1',
      bidId: 'b2',
      retractedAt: '2026-12-10T17:00:00Z',
    })
    expect(changed).toBe(true)
    expect(auction).toMatchObject({ highBid: 1_480_000, bidCount: 2 })
  })

  it('ignores another auction', () => {
    const auction = auctionFixture({ endsAt })
    expect(applyLiveMessage(auction, { type: 'auction_extended', auctionId: 'other', endsAt: '2026-12-11T00:00:00Z' })).toBe(false)
    expect(auction.endsAt).toBe(endsAt)
  })
})
