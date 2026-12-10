import { cn } from '@bidding/ui/lib/utils'
import type { BidHistory } from '@/features/auction/types/auction'
import { price } from '@/features/auction/utils/price'
import { t } from '@/lib/i18n'
import type { Rates } from '@/lib/money'
import { formatAgo } from '@/lib/timer'

type BidListProps = {
  history?: BidHistory
  bidCount: number
  bidderCount: number
  now: Date
  rates?: Rates
}

// BidList is the "Bids" block (docs/design.md §4): newest first, `bidder · when` on the left,
// EUR bold + ≈ MDL small on the right. Bidders are numbers (the API never names them); the
// viewer's own bids say "You" in accent. Retracted bids stay, struck through.
export function BidList({ history, bidCount, bidderCount, now, rates }: BidListProps) {
  return (
    <section aria-labelledby="bids-title">
      <h2 id="bids-title" className="mb-1 text-[17px] font-bold md:mb-1.5 md:text-[19px]">
        {t('auction.bids')}{' '}
        <span className="text-[15px] font-medium text-muted">
          · {t('auction.bidsAndBidders', { bids: bidCount, bidders: bidderCount })}
        </span>
      </h2>
      {history && history.bids.length === 0 && <p className="py-2.5 text-sm text-muted">{t('bids.none')}</p>}
      <ul>
        {history?.bids.map((bid) => {
          const shown = price(bid.amount, history.currency, rates)
          return (
            <li
              key={bid.id}
              className={cn(
                'flex items-center justify-between gap-3 border-b border-line-soft py-2.5 text-sm md:py-2.75 md:text-[15px]',
                bid.retractedAt && 'text-muted line-through',
              )}
            >
              <span>
                <span className={bid.mine ? 'font-bold text-accent' : 'font-semibold'}>
                  {bid.mine ? t('auction.you') : t('bids.bidder', { n: bid.bidderNumber })}
                </span>{' '}
                <span className="text-muted">
                  · {bid.retractedAt ? t('bids.retracted') : formatAgo(new Date(bid.placedAt), now)}
                </span>
              </span>
              <span className="text-right leading-tight">
                <b className="tabular-nums">{shown.main}</b>
                {shown.sub && (
                  <>
                    <br />
                    <span className="text-xs text-muted">{shown.sub}</span>
                  </>
                )}
              </span>
            </li>
          )
        })}
      </ul>
    </section>
  )
}
