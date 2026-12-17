import type { Currency } from '@/lib/money'

// Mirrors api/openapi.yaml: AuctionView (GET /api/auctions/{id}), BidHistory and Bid
// (GET …/bids), PlaceBidRequest / PlacedBid (POST …/bids) and the WS* live messages.
// Hand-written; amounts are minor units of `currency`, times ISO 8601 strings.

export type Phase = 'upcoming' | 'live' | 'ended'

export type AuctionView = {
  id: string
  listingId: string
  phase: Phase
  startsAt: string
  endsAt: string // moves later with each anti-sniping extension
  type: 'english_auction' | 'reserve_auction' | 'buy_it_now'
  title: string
  description: string
  currency: Currency
  startPrice: number
  buyNowPrice: number | null
  car: CarSpecs
  photos: Photo[]
  seller: { emailVerified: boolean; phoneVerified: boolean; memberSince: string }
  highBid: number | null
  noReserve: boolean
  reserveMet: boolean
  bidCount: number
  bidderCount: number
}

export type CarSpecs = {
  make: string
  model: string
  year: number
  mileageKm: number
  fuel: 'petrol' | 'diesel' | 'lpg' | 'hybrid' | 'plug_in_hybrid' | 'electric'
  gearbox: 'manual' | 'automatic'
  drivetrain: 'fwd' | 'rwd' | 'awd'
  body: string
  engineCc: number // 0 for electric
  powerHp: number
  color: 'black' | 'white' | 'silver' | 'grey' | 'blue' | 'red' | 'green' | 'brown' | 'beige' | 'yellow' | 'orange' | 'other'
  steering: 'left' | 'right'
  vin: string // masked after the 11th character
  region: string
  sector: string
  highlights: string
}

export type Photo = { url: string; width: number; height: number }

export type Bid = {
  id: string
  bidderNumber: number
  mine: boolean
  amount: number
  placedAt: string
  retractedAt?: string
}

export type BidHistory = {
  auctionId: string
  currency: Currency
  highBid: Bid | null
  minimumBid: number
  bids: Bid[] // newest first, retracted ones included
}

export type PlaceBidRequest = { auctionId: string; amount: number; currency: Currency }

export type PlacedBid = { id: string; amount: number; currency: Currency; placedAt: string }

export type BidPlacedMessage = {
  type: 'bid_placed'
  auctionId: string
  bidId: string
  amount: number
  currency: Currency
  placedAt: string
  endsAt: string
}

export type AuctionStartedMessage = { type: 'auction_started'; auctionId: string; endsAt: string }

// No new high bid in it: the page refetches (live.go says why).
export type BidRetractedMessage = { type: 'bid_retracted'; auctionId: string; bidId: string; retractedAt: string }

export type AuctionExtendedMessage = { type: 'auction_extended'; auctionId: string; endsAt: string }

export type AuctionEndedMessage = {
  type: 'auction_ended'
  auctionId: string
  endedAt: string
  highBid: number | null
  reserveMet: boolean
  boughtNow: boolean
}

export type AuctionMessage =
  | AuctionStartedMessage
  | BidPlacedMessage
  | BidRetractedMessage
  | AuctionExtendedMessage
  | AuctionEndedMessage
