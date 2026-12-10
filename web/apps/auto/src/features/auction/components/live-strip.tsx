import { cn } from '@bidding/ui/lib/utils'
import type { AuctionView } from '@/features/auction/types/auction'
import type { AuctionClock } from '@/features/auction/utils/clock'
import { price } from '@/features/auction/utils/price'
import { t } from '@/lib/i18n'
import type { Rates } from '@/lib/money'

type LiveStripProps = {
  auction: AuctionView
  clock: AuctionClock
  rates?: Rates
  // page: between hairlines under the title (phone); panel: inside the BidPanel (tablet/desktop).
  variant?: 'page' | 'panel'
}

// LiveStrip (docs/design.md §4): two columns split by a hairline — the current bid (EUR + ≈ MDL)
// and the countdown with "N bids · M bidders". Before the first bid the left column is the
// starting price; after the end it is the final bid.
export function LiveStrip({ auction, clock, rates, variant = 'page' }: LiveStripProps) {
  const amount = auction.highBid ?? auction.startPrice
  const shown = price(amount, auction.currency, rates)
  const label =
    auction.highBid === null ? 'auction.startingPrice' : clock.phase === 'ended' ? 'auction.finalBid' : 'auction.currentBid'

  return (
    <div className={cn('grid grid-cols-2', variant === 'page' && 'border-y border-line')}>
      <div className={cn(variant === 'page' && 'py-3 pr-3')}>
        <p className="text-xs text-muted">{t(label)}</p>
        <p
          className={cn(
            'leading-[1.15] font-extrabold tracking-[-0.02em] tabular-nums',
            variant === 'page' ? 'text-[26px]' : 'text-2xl',
          )}
        >
          {shown.main}
        </p>
        {shown.sub && <p className="text-xs text-muted tabular-nums">{shown.sub}</p>}
      </div>
      <div className={cn('border-l border-line', variant === 'page' ? 'py-3 pl-3.5' : 'pl-3.5')}>
        <p className="text-xs text-muted">{t(clock.label)}</p>
        <p
          role="timer"
          aria-live="off"
          className={cn('font-mono text-2xl leading-[1.3] font-bold', clock.phase === 'live' ? 'text-accent' : 'text-ink')}
        >
          {clock.text}
        </p>
        <p className="text-xs text-muted">
          {t('auction.bidsAndBidders', { bids: auction.bidCount, bidders: auction.bidderCount })}
        </p>
      </div>
    </div>
  )
}
