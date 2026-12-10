import type { ListingCardData } from '@/components/listing-card'
import type { Currency } from '@/lib/money'

// Mirrors MyBid, MyCar and the watchlist's SearchCard in api/openapi.yaml (/api/me/*).
export type BidStatus = 'winning' | 'outbid' | 'won' | 'lost'

export type MyBid = {
  auctionId: string
  listingId: string
  title: string
  highlights: string
  photoUrl: string | null
  state: string // the auction's state
  status: BidStatus
  startsAt: string
  endsAt: string
  currency: Currency
  myBid: number
  highBid: number
  price: number | null // the agreed price once won
  lastBidAt: string
}

export type CarStatus =
  | 'draft'
  | 'in_review'
  | 'needs_changes'
  | 'scheduled'
  | 'live'
  | 'deal'
  | 'sold'
  | 'unsold'
  | 'relisted'
  | 'cancelled'

export type MyCar = {
  listingId: string
  auctionId: string | null
  title: string
  highlights: string
  photoUrl: string | null
  status: CarStatus
  auctionState: string | null
  rejectionReason?: string
  startsAt: string | null
  endsAt: string | null
  currency: Currency
  startPrice: number
  highBid: number | null
  bidCount: number
  price: number | null
  createdAt: string
}

// A watched auction: a search card (GET /api/me/watchlist answers like GET /api/search).
export type WatchedCard = ListingCardData & { id: string; watched: boolean }

export type WatchlistPage = { items: WatchedCard[]; page: number; pageSize: number; total: number }

export type ActivityTab = 'bids' | 'cars' | 'watching'

export const ACTIVITY_TABS: ActivityTab[] = ['bids', 'cars', 'watching']
