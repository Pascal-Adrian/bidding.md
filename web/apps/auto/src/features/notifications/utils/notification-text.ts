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
    case 'second_chance_offer':
      return { title: 'notifications.secondChance.title', body: 'notifications.secondChance.body' }
  }
}

// Where tapping a notification leads: the auction while it runs, the deal page after it.
export function targetOf(n: Notification): string {
  return n.kind === 'outbid' ? `/auctions/${n.auctionId}` : `/deals/${n.auctionId}`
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
