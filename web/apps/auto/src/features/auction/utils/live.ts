import type { AuctionMessage, AuctionView } from '@/features/auction/types/auction'

// applyLiveMessage folds one /ws message into the cached auction (an Immer draft, so it is
// changed in place). It returns whether the message changed what the bids look like, so the
// caller can refetch the bid history for bidder numbers (messages carry none).
//
// auction_ended is final: its highBid includes every accepted bid, so bid_placed and
// auction_extended arriving after it are ignored (the server publishes them separately and
// can't promise the order). Times only move later: an older extension never shortens the clock.
export function applyLiveMessage(auction: AuctionView, message: AuctionMessage): boolean {
  if (message.auctionId !== auction.id || auction.phase === 'ended') {
    return false
  }
  switch (message.type) {
    case 'bid_placed':
      auction.phase = 'live'
      auction.highBid = Math.max(auction.highBid ?? 0, message.amount)
      auction.bidCount += 1
      auction.endsAt = later(auction.endsAt, message.endsAt)
      return true
    case 'auction_extended':
      auction.phase = 'live'
      auction.endsAt = later(auction.endsAt, message.endsAt)
      return false
    case 'auction_ended':
      auction.phase = 'ended'
      auction.highBid = message.highBid
      auction.reserveMet = !auction.noReserve && message.reserveMet
      auction.endsAt = message.endedAt
      return true
  }
}

function later(a: string, b: string): string {
  return new Date(b).getTime() > new Date(a).getTime() ? b : a
}
