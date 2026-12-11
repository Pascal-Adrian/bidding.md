import type { BidHistory } from '@/features/auction/types/auction'
import { t } from '@/lib/i18n'
import type { Rates } from '@/lib/money'
import { price } from '@/features/auction/utils/price'

// BidStatusRow (docs/design.md §4): a dot and a line about the viewer's own bids —
// "You are the highest bidder" (accent) or "You were outbid. Your bid: €14,400" (ink).
// Nothing for someone who hasn't bid (or isn't logged in: no bid is `mine`).
export function BidStatusRow({ history, rates, className }: { history?: BidHistory; rates?: Rates; className?: string }) {
  if (!history) {
    return null
  }
  if (history.highBid?.mine) {
    return (
      <p className={className}>
        <span className="flex items-center gap-2 text-sm font-semibold text-accent">
          <span className="size-2 flex-none rounded-full bg-accent" aria-hidden />
          {t('auction.highestBidder')}
        </span>
      </p>
    )
  }
  const mine = history.bids.find((b) => b.mine && !b.retractedAt) // newest first: the latest
  if (!mine) {
    return null
  }
  return (
    <p className={className}>
      <span className="flex items-center gap-2 text-sm">
        <span className="size-2 flex-none rounded-full bg-ink" aria-hidden />
        <span>{t('auction.outbid', { amount: price(mine.amount, history.currency, rates).main })}</span>
      </span>
    </p>
  )
}
