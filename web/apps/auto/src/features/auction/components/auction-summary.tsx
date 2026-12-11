import { formatLocation } from '@/config/regions'
import type { AuctionView } from '@/features/auction/types/auction'
import { t } from '@/lib/i18n'

// AuctionSummary is the status line and the title block (docs/design.md §4 Auction page):
// "RESERVE MET" (accent) / "RESERVE NOT MET" (muted) — nothing for a no-reserve auction, which
// shows the "No reserve" tag instead — then the h1, the seller's highlights and the location.
export function AuctionSummary({ auction, ended }: { auction: AuctionView; ended: boolean }) {
  return (
    <div>
      <p className="flex flex-wrap items-center gap-x-3 gap-y-1 text-xs font-bold tracking-[.05em] uppercase">
        {ended && <span className="text-ink">{t('auction.ended')}</span>}
        {!auction.noReserve &&
          (auction.reserveMet ? (
            <span className="text-accent">{t('auction.reserveMet')}</span>
          ) : (
            <span className="text-muted">{t('auction.reserveNotMet')}</span>
          ))}
        {auction.noReserve && (
          <span className="inline-flex h-5.5 items-center rounded-md bg-accent-soft px-2 font-semibold tracking-normal text-accent normal-case">
            {t('card.noReserve')}
          </span>
        )}
      </p>
      <h1 className="mt-1 text-2xl leading-[1.15] font-extrabold tracking-[-0.03em] md:text-[28px] md:leading-[1.12] lg:text-[34px] lg:leading-[1.1]">
        {auction.title}
      </h1>
      {auction.car.highlights && (
        <p className="mt-1 text-[15px] text-ink-2 md:mt-1.5 md:text-[17px]">{auction.car.highlights}</p>
      )}
      <p className="mt-0.5 text-[13px] text-muted md:text-sm">{formatLocation(auction.car.region, auction.car.sector)}</p>
    </div>
  )
}
