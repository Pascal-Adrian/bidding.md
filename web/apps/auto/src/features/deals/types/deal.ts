import type { Currency } from '@/lib/money'

// Mirrors Order, Deal, Thread, ThreadView and ThreadMessage in api/openapi.yaml
// (/api/auctions/{id}/order, /api/auctions/{id}/deal, /api/orders/*, /api/threads/*).
export type Side = 'buyer' | 'seller'

export type FeeProvider = 'maib' | 'paynet' | 'mia'

export type Order = {
  id: string
  auctionId: string
  listingId: string
  listingTitle: string
  role: Side
  status: 'awaiting_fee' | 'in_progress' | 'completed' | 'cancelled'
  price: number
  currency: Currency
  deadlineAt: string
  completedAt?: string
  cancelledAt?: string
  overdueAt?: string
  // The seller gets only the status. The buyer gets amount + currency once a charge exists
  // (pending, paid…) and quoteEur (EUR minor units) while unpaid or failed.
  fee: {
    status: 'unpaid' | 'pending' | 'paid' | 'failed' | 'refund_due' | 'refunded'
    amount?: number
    currency?: Currency
    quoteEur?: number
    provider?: FeeProvider
    redirectUrl?: string
  }
  checklist: {
    steps: boolean[] // the caller's four steps
    confirmedAt?: string
    otherStepsDone: number
    otherConfirmed: boolean
  }
  contact: { role: Side; email: string; phone?: string } | null // the other side, once the fee is paid
}

export type Deal = {
  auctionId: string
  listingId: string
  state: string
  role: Side
  currency: Currency
  price: number
  reserveMet: boolean
  offer: { amount: number; by: Side } | null
  deadlineAt?: string
  sellerMustAccept: boolean
}

export type ThreadMessage = {
  id: string
  authorId: string
  authorRole: Side | 'moderator'
  body: string
  createdAt: string
}

export type Thread = {
  id: string
  auctionId: string
  listingId: string
  sellerId: string
  buyerId: string
  openedAt: string
  closedAt?: string
  overdueAt?: string
}

export type ThreadView = Thread & {
  role: Side | 'moderator'
  messages: ThreadMessage[]
}
