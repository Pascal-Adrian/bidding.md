import type { Notification } from '@/features/notifications/types/notification'
import { AUCTION_TIME_ZONE } from '@/lib/timer'
import type { MessageKey } from '@/lib/i18n'

// The title and body keys for a notification: kind + role pick the copy (the API stores facts,
// not text, so the UI can be translated).
export function textKeys(n: Notification): { title: MessageKey; body: MessageKey } {
  switch (n.kind) {
    case 'outbid':
      return { title: 'notifications.outbid.title', body: 'notifications.outbid.body' }
    case 'auction_won':
      return n.role === 'seller'
        ? { title: 'notifications.soldToBuyer.title', body: 'notifications.soldToBuyer.body' }
        : { title: 'notifications.won.title', body: 'notifications.won.body' }
    case 'auction_sold':
      return { title: 'notifications.completed.title', body: 'notifications.completed.body' }
    case 'reserve_not_met':
      return n.role === 'seller'
        ? { title: 'notifications.reserveSeller.title', body: 'notifications.reserveSeller.body' }
        : { title: 'notifications.reserveBidder.title', body: 'notifications.reserveBidder.body' }
    case 'negotiation_offer':
      return n.role === 'seller'
        ? { title: 'notifications.offerSeller.title', body: 'notifications.offerSeller.body' }
        : { title: 'notifications.offerBidder.title', body: 'notifications.offerBidder.body' }
    case 'second_chance_offer':
      return n.role === 'seller'
        ? { title: 'notifications.secondChanceSeller.title', body: 'notifications.secondChanceSeller.body' }
        : { title: 'notifications.secondChance.title', body: 'notifications.secondChance.body' }
    case 'second_chance_accepted':
      return n.role === 'seller'
        ? { title: 'notifications.acceptedSeller.title', body: 'notifications.acceptedSeller.body' }
        : { title: 'notifications.acceptedBidder.title', body: 'notifications.acceptedBidder.body' }
    case 'auction_unsold':
      return { title: 'notifications.unsold.title', body: 'notifications.unsold.body' }
    case 'deal_declined':
      return n.role === 'seller'
        ? { title: 'notifications.declinedSeller.title', body: 'notifications.declinedSeller.body' }
        : { title: 'notifications.declinedBidder.title', body: 'notifications.declinedBidder.body' }
    case 'deal_expired':
      return n.role === 'seller'
        ? { title: 'notifications.expired.title', body: 'notifications.expired.sellerBody' }
        : { title: 'notifications.expired.title', body: 'notifications.expired.bidderBody' }
    case 'deal_closed':
      if (n.role === 'seller') {
        return { title: 'notifications.closed.title', body: 'notifications.closed.sellerBody' }
      }
      return n.role === 'buyer'
        ? { title: 'notifications.closed.title', body: 'notifications.closed.buyerBody' }
        : { title: 'notifications.closed.title', body: 'notifications.closed.bidderBody' }
  }
}

// Where tapping a notification leads: the auction while it runs, the deal page after it. Once the
// car is unsold there is no deal page, except for a buyer who had won (their order is on it): the
// seller goes to My activity, where the car can be relisted, and the bidder to the auction.
export function targetOf(n: Notification): string {
  switch (n.kind) {
    case 'outbid':
      return `/auctions/${n.auctionId}`
    case 'auction_unsold':
    case 'deal_declined':
    case 'deal_expired':
    case 'deal_closed':
      if (n.role === 'seller') {
        return '/activity'
      }
      return n.role === 'buyer' ? `/deals/${n.auctionId}` : `/auctions/${n.auctionId}`
    default:
      return `/deals/${n.auctionId}`
  }
}

export type Group = 'today' | 'yesterday' | 'earlier'

const dayFormat = new Intl.DateTimeFormat('en-CA', { timeZone: AUCTION_TIME_ZONE }) // YYYY-MM-DD

// groupOf puts a notification under Today, Yesterday or Earlier, by the calendar day in
// Chișinău (the platform's time zone, like every date on the site).
export function groupOf(createdAt: Date, now: Date): Group {
  const day = dayFormat.format(createdAt)
  if (day === dayFormat.format(now)) {
    return 'today'
  }
  return day === dayFormat.format(new Date(now.getTime() - 24 * 60 * 60 * 1000)) ? 'yesterday' : 'earlier'
}
