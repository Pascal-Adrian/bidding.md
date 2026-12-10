import type { Currency } from '@/lib/money'

// Mirrors Notification and NotificationPage in api/openapi.yaml (/api/notifications).
export type NotificationKind = 'outbid' | 'auction_won' | 'auction_sold' | 'reserve_not_met' | 'second_chance_offer'

export type NotificationRole = 'bidder' | 'buyer' | 'seller'

export type Notification = {
  id: string
  kind: NotificationKind
  role: NotificationRole
  auctionId: string
  listingId: string
  listingTitle: string
  amount: number // minor units of currency
  currency: Currency
  createdAt: string
  readAt: string | null
}

export type NotificationPage = {
  notifications: Notification[]
  unreadCount: number
  nextBefore: string | null
}
