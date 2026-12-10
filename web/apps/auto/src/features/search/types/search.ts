import type { Currency } from '@/lib/money'

// The list tab of GET /api/search. "No reserve" is not a status: that tab sends noReserve=true.
export type SearchStatus = 'live' | 'ending_today' | 'upcoming' | 'results'

// SearchCard is one listing of GET /api/search (api/openapi.yaml SearchCard):
// what the ListingCard shows. Times are ISO strings; amounts are minor units.
export type SearchCard = {
  id: string // the listing
  auctionId: string | null // the auction page; null for a moment after approval
  type: 'english_auction' | 'reserve_auction' | 'buy_it_now'
  title: string
  highlights: string
  region: string
  sector: string
  photoUrl: string | null
  status: SearchStatus
  startsAt: string | null
  endsAt: string | null
  price: number
  currency: Currency
  priceEur: number
  priceIsBid: boolean
  noReserve: boolean
  watched: boolean // on the caller's watchlist; false when logged out
}

export type SearchPage = {
  items: SearchCard[]
  page: number
  pageSize: number
  total: number
}

// The text tabs of the auctions page (docs/design.md §4 Tabs), kept in ?tab=.
export type ListTab = 'live' | 'ending_today' | 'no_reserve' | 'upcoming' | 'results'

export const LIST_TABS: ListTab[] = ['live', 'ending_today', 'no_reserve', 'upcoming', 'results']
