import type { Currency } from '@/lib/money'

// Mirrors Notification and NotificationPage in api/openapi.yaml (/api/notifications).
export type NotificationKind =
  | 'outbid'
  | 'auction_won'
  | 'auction_sold'
  | 'reserve_not_met'
  | 'negotiation_offer'
  | 'second_chance_offer'
  | 'second_chance_accepted'
  | 'auction_unsold'
  | 'deal_declined'
  | 'deal_expired'
  | 'deal_closed'

export type NotificationRole = 'bidder' | 'buyer' | 'seller'

export type Notification = {
  id: string
  kind: NotificationKind
  role: NotificationRole
  auctionId: string
  listingId: string
  listingTitle: string
  // Minor units of currency; both absent for auction_unsold and deal_*.
  amount?: number
  currency?: Currency
  createdAt: string
  readAt: string | null
}

export type NotificationPage = {
  notifications: Notification[]
  unreadCount: number
  nextBefore: string | null
}
