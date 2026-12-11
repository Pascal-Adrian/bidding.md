// Mirrors the admin schemas in api/openapi.yaml (/api/admin/*, and the moderator's view of
// /api/threads/{id}). Hand-written; there is no codegen.
import type { Currency } from '@/lib/money'

export type CheckName = 'vin' | 'photos' | 'mileage' | 'price'

export type ReviewCheck = { name: CheckName; ok: boolean }

// A car listing waiting for review (GET /api/admin/review-queue).
export type QueueItem = {
  listingId: string
  title: string
  description: string
  currency: Currency
  startPrice: number // minor units, in currency
  reserve: number // 0 = no reserve
  buyNow: number // 0 = none
  startPriceEur: number
  submittedAt: string
  resubmitted: boolean
  startsAt: string | null // the seller's proposed window; null = the default
  endsAt: string | null
  car: {
    make: string
    model: string
    year: number
    mileageKm: number
    fuel: string
    gearbox: string
    drivetrain: string
    body: string
    engineCc: number
    powerHp: number
    color: string
    vin: string
    region: string
    sector: string
    highlights: string
  }
  seller: { id: string; email: string; name: string; since: string; sales: number }
  photos: string[]
  checks: ReviewCheck[]
}

export type DealStatus =
  | 'in_progress'
  | 'reported'
  | 'overdue'
  | 'negotiation'
  | 'backed_out'
  | 'resolved'

export type DealParty = { id: string; email: string; name: string; steps: number }

// A finished-auction deal (GET /api/admin/deals): one deal thread.
export type AdminDeal = {
  threadId: string
  auctionId: string
  listingId: string
  title: string
  currency: Currency
  auctionState: string
  endedAt: string
  price: number // the final price, or the high bid in a negotiation; 0 = none
  hasReserve: boolean
  reserveMet: boolean
  buyer: DealParty
  seller: DealParty
  orderStatus: string // '' = no order yet
  deadlineAt: string | null
  openedAt: string
  overdueAt: string | null
  reports: number
  status: DealStatus
}

export type DealReport = {
  messageId: string
  reporterId: string
  reporterRole: 'buyer' | 'seller'
  reason: string
  reportedAt: string
}

// The moderator's view of a thread (GET /api/threads/{id} as an admin).
export type ModeratorMessage = {
  id: string
  authorId: string
  authorRole: 'buyer' | 'seller' | 'moderator'
  body: string
  createdAt: string
  reports?: number
}

export type ModeratorThread = {
  id: string
  auctionId: string
  sellerId: string
  buyerId: string
  closedAt?: string
  role: 'buyer' | 'seller' | 'moderator'
  messages: ModeratorMessage[]
}

export type ModeratorActionKind = 'warn' | 'suspend' | 'back_out' | 'second_chance' | 'extend_negotiation' | 'close'

// POST /api/admin/threads/{id}/actions
export type ModeratorActionRequest = {
  threadId: string
  action: ModeratorActionKind
  userId?: string // warn, suspend
  days?: number // suspend
  hours?: number // extend_negotiation
  note?: string
}

export type AdminUser = {
  id: string
  email: string
  name: string
  role: 'user' | 'admin'
  createdAt: string
  emailVerified: boolean
  phoneVerified: boolean
  suspended: boolean
  suspendedUntil: string | null
  purchases: number
  sales: number
  backedOut: number
}

export type UsersPage = { users: AdminUser[]; total: number; page: number; pageSize: number }

export type LoggedEvent = {
  id: number
  name: string // e.g. auction.ended
  payload: Record<string, unknown>
  loggedAt: string
}

export type EventsPage = { events: LoggedEvent[]; nextBefore: number | null }
