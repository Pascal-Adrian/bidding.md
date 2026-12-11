import type { AuctionView, BidHistory } from '@/features/auction/types/auction'

// Test data for the auction page: a live EUR reserve auction (reserve not met) with no bids.
// Times are relative to when the fixture is built, so the countdown is predictable.
export function auctionFixture(overrides: Partial<AuctionView> = {}): AuctionView {
  const now = Date.now()
  return {
    id: 'a1',
    listingId: 'l1',
    phase: 'live',
    startsAt: new Date(now - 86_400_000).toISOString(),
    endsAt: new Date(now + 3_600_000).toISOString(), // in an hour
    type: 'reserve_auction',
    title: '2018 Volkswagen Passat B8 Variant',
    description: 'One owner in Moldova, full service history.',
    currency: 'EUR',
    startPrice: 1_400_000,
    buyNowPrice: null,
    car: {
      make: 'Volkswagen',
      model: 'Passat B8 Variant',
      year: 2018,
      mileageKm: 148_000,
      fuel: 'diesel',
      gearbox: 'automatic',
      drivetrain: 'fwd',
      body: 'Estate',
      engineCc: 1968,
      powerHp: 150,
      color: 'grey',
      steering: 'left',
      vin: 'WVWZZZ3CZJE••••••',
      region: 'chisinau',
      sector: 'botanica',
      highlights: '2.0 TDI, DSG, full service history',
    },
    photos: [],
    seller: { emailVerified: true, phoneVerified: true, memberSince: '2026-03-01T10:00:00Z' },
    highBid: 1_460_000,
    noReserve: false,
    reserveMet: false,
    bidCount: 1,
    bidderCount: 1,
    ...overrides,
  }
}

// The matching history: one bid of €14,600 by bidder 1, so the minimum is €14,700.
export function historyFixture(overrides: Partial<BidHistory> = {}): BidHistory {
  const bid = { id: 'b1', bidderNumber: 1, mine: false, amount: 1_460_000, placedAt: new Date().toISOString() }
  return { auctionId: 'a1', currency: 'EUR', highBid: bid, minimumBid: 1_470_000, bids: [bid], ...overrides }
}
