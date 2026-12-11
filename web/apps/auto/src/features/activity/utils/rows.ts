import type { MyBid, MyCar } from '@/features/activity/types/activity'
import { t, type MessageKey } from '@/lib/i18n'
import { formatAmount } from '@/lib/money'
import { formatTimer } from '@/lib/timer'

// The chip kinds of docs/design.md §4 My activity.
export type ChipKind = 'neutral' | 'soft' | 'accent' | 'dark'

export type RowAction =
  | { kind: 'link'; label: MessageKey; to: string; primary: boolean }
  | { kind: 'relist'; label: MessageKey; listingId: string }

// RowView is one row of My activity, whatever its source: what the ActivityRow draws.
export type RowView = {
  key: string
  href?: string // the title's link
  photoUrl: string | null
  chip: { label: MessageKey; kind: ChipKind }
  timer?: string
  title: string
  sub: string
  amount?: string
  amountLabel?: string
  action?: RowAction
}

const RUNNING = new Set(['scheduled', 'active', 'extended'])

function timerOf(startsAt: string | null, endsAt: string | null, now: Date): string | undefined {
  if (!startsAt || !endsAt) {
    return undefined
  }
  return formatTimer({ startsAt: new Date(startsAt), endsAt: new Date(endsAt), now }).text
}

// bidRow: winning / outbid while the auction runs (outbid → "Bid again"), won (→ "Complete",
// the deal page) or lost after.
export function bidRow(b: MyBid, now: Date): RowView {
  const money = (amountMinor: number) => formatAmount({ amountMinor, currency: b.currency })
  const base = {
    key: b.auctionId,
    href: `/auctions/${b.auctionId}`,
    photoUrl: b.photoUrl,
    title: b.title,
    sub: b.highlights,
    timer: RUNNING.has(b.state) ? timerOf(b.startsAt, b.endsAt, now) : undefined,
  }
  switch (b.status) {
    case 'winning':
      return { ...base, chip: { label: 'activity.status.winning', kind: 'soft' }, amount: money(b.myBid), amountLabel: t('activity.amount.yourBid') }
    case 'outbid':
      return {
        ...base,
        chip: { label: 'activity.status.outbid', kind: 'dark' },
        amount: money(b.highBid),
        amountLabel: t('activity.amount.yourBidWas', { amount: money(b.myBid) }),
        action: { kind: 'link', label: 'activity.action.bidAgain', to: `/auctions/${b.auctionId}`, primary: true },
      }
    case 'won':
      return {
        ...base,
        href: `/deals/${b.auctionId}`,
        chip: { label: 'activity.status.won', kind: 'accent' },
        amount: money(b.price ?? b.highBid),
        amountLabel: t('activity.amount.finalPrice'),
        action:
          b.state === 'sold'
            ? { kind: 'link', label: 'activity.action.seeSteps', to: `/deals/${b.auctionId}`, primary: false }
            : { kind: 'link', label: 'activity.action.complete', to: `/deals/${b.auctionId}`, primary: true },
      }
    case 'lost':
      return { ...base, chip: { label: 'activity.status.lost', kind: 'neutral' }, amount: money(b.highBid), amountLabel: t('activity.amount.finalBid') }
  }
}

const carChips: Record<MyCar['status'], { label: MessageKey; kind: ChipKind }> = {
  draft: { label: 'activity.status.draft', kind: 'neutral' },
  in_review: { label: 'activity.status.inReview', kind: 'soft' },
  needs_changes: { label: 'activity.status.needsChanges', kind: 'dark' },
  scheduled: { label: 'activity.status.scheduled', kind: 'neutral' },
  live: { label: 'activity.status.live', kind: 'soft' },
  deal: { label: 'activity.status.deal', kind: 'accent' },
  sold: { label: 'activity.status.sold', kind: 'accent' },
  unsold: { label: 'activity.status.unsold', kind: 'neutral' },
  relisted: { label: 'activity.status.relisted', kind: 'neutral' },
  cancelled: { label: 'activity.status.cancelled', kind: 'neutral' },
}

// carRow: the seller's listing. Draft → "Continue" and needs changes → "Fix" (the sell form),
// a deal or a sale → "See steps" (the deal page), unsold → "Relist" (Prototype clone).
export function carRow(c: MyCar, now: Date): RowView {
  const money = (amountMinor: number) => formatAmount({ amountMinor, currency: c.currency })
  const row: RowView = {
    key: c.listingId,
    href: c.auctionId ? `/auctions/${c.auctionId}` : `/sell/${c.listingId}`,
    photoUrl: c.photoUrl,
    chip: carChips[c.status],
    title: c.title,
    sub: c.status === 'needs_changes' && c.rejectionReason ? c.rejectionReason : c.highlights,
    amount: money(c.startPrice),
    amountLabel: t('activity.amount.startPrice'),
  }
  if (c.status === 'scheduled' || c.status === 'live') {
    row.timer = timerOf(c.startsAt, c.endsAt, now)
  }
  if (c.highBid !== null && c.status !== 'draft') {
    row.amount = money(c.highBid)
    row.amountLabel = t('activity.amount.highBid', { count: c.bidCount })
  }
  if (c.price !== null && (c.status === 'deal' || c.status === 'sold')) {
    row.amount = money(c.price)
    row.amountLabel = t('activity.amount.finalPrice')
  }
  switch (c.status) {
    case 'draft':
      row.action = { kind: 'link', label: 'activity.action.continue', to: `/sell/${c.listingId}`, primary: false }
      break
    case 'needs_changes':
      row.action = { kind: 'link', label: 'activity.action.fix', to: `/sell/${c.listingId}`, primary: true }
      break
    case 'deal':
    case 'sold':
      row.href = `/deals/${c.auctionId ?? ''}`
      row.action = { kind: 'link', label: 'activity.action.seeSteps', to: `/deals/${c.auctionId ?? ''}`, primary: c.status === 'deal' }
      break
    case 'unsold':
      row.action = { kind: 'relist', label: 'activity.action.relist', listingId: c.listingId }
      break
  }
  return row
}
