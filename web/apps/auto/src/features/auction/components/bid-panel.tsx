import { useState } from 'react'
import { Link } from 'react-router'
import { Button } from '@bidding/ui/components/button'
import { BidStatusRow } from '@/features/auction/components/bid-status-row'
import { BuyNow } from '@/features/auction/components/buy-now'
import { LiveStrip } from '@/features/auction/components/live-strip'
import { usePlaceBid } from '@/features/auction/hooks/use-place-bid'
import type { AuctionView, BidHistory } from '@/features/auction/types/auction'
import { MAX_BID_MINOR, QUICK_ADDS_MINOR, STEP_MINOR, parseBid } from '@/features/auction/utils/bid'
import type { AuctionClock } from '@/features/auction/utils/clock'
import { bidPrice } from '@/features/auction/utils/price'
import { t, type MessageKey } from '@/lib/i18n'
import { CURRENCY_SYMBOL, formatAmount, type Rates } from '@/lib/money'

type BidPanelProps = {
  auction: AuctionView
  history?: BidHistory
  clock: AuctionClock
  rates?: Rates
  loginHref?: string
}

// BidPanel (docs/design.md §4, tablet and desktop): the sticky aside — the only bordered box —
// with the live strip, the viewer's bid status, the "Your bid" input (currency prefix, amount,
// the approximation on the right), "Minimum … · step €100", quick buttons, "Place bid" and the
// anti-sniping note. 300 px on tablet, 380 px on desktop.
export function BidPanel({ auction, history, clock, rates, loginHref }: BidPanelProps) {
  const [text, setText] = useState('')
  // A problem found before sending (empty or below the minimum); the API's refusals come from
  // usePlaceBid. The newer of the two is shown.
  const [localError, setLocalError] = useState<MessageKey | null>(null)
  const [placed, setPlaced] = useState(false)
  const { place, isPlacing, errorKey, reset } = usePlaceBid(auction)

  const minimum = history?.minimumBid
  const typed = parseBid(text)
  const base = Math.max(typed ?? 0, auction.highBid ?? auction.startPrice)
  const shown = typed !== undefined ? bidPrice(typed, auction.currency, rates) : undefined
  const fmt = (amountMinor: number) => formatAmount({ amountMinor, currency: auction.currency })
  const message = localError ?? errorKey

  const edit = (next: string) => {
    setText(next)
    setLocalError(null)
    setPlaced(false)
    reset()
  }

  return (
    <aside
      aria-label={t('bid.panel')}
      className="sticky top-22 hidden w-75 flex-none flex-col gap-4 rounded-2xl border border-line p-4.5 md:flex lg:top-24 lg:w-95 lg:p-5.5"
    >
      <LiveStrip auction={auction} clock={clock} rates={rates} variant="panel" />
      <BidStatusRow history={history} rates={rates} className="border-y border-line py-2.5" />

      {loginHref ? (
        <Button asChild size="form" className="h-13.5 font-bold">
          <Link to={loginHref}>{t('bid.logIn')}</Link>
        </Button>
      ) : (
        <form
          className="flex flex-col gap-4"
          onSubmit={async (event) => {
            event.preventDefault()
            if (minimum === undefined) {
              return
            }
            if (typed === undefined || typed < minimum) {
              setLocalError(typed === undefined ? 'bid.error.empty' : 'bid.error.tooLow')
              return
            }
            setLocalError(null)
            if (await place(typed)) {
              setText('')
              setPlaced(true)
            }
          }}
        >
          <div>
            <label htmlFor="bid-amount" className="text-[13px] font-semibold">
              {t('bid.yours')}
            </label>
            <div className="mt-1.5 flex h-13.5 items-center gap-2 rounded-xl border-2 border-accent px-3.5 focus-within:ring-[3px] focus-within:ring-accent/40">
              <span className="text-xl font-bold text-muted" aria-hidden>
                {CURRENCY_SYMBOL[auction.currency]}
              </span>
              <input
                id="bid-amount"
                inputMode="numeric"
                autoComplete="off"
                value={text}
                placeholder={minimum !== undefined ? String(minimum / 100) : ''}
                onChange={(e) => edit(e.target.value)}
                aria-describedby="bid-minimum"
                aria-invalid={localError !== null}
                className="min-w-0 flex-1 bg-transparent text-[22px] font-extrabold tabular-nums outline-none placeholder:text-line-strong"
              />
              {shown?.sub && <span className="text-xs whitespace-nowrap text-muted">{shown.sub}</span>}
            </div>
            <p id="bid-minimum" className="mt-1.5 text-[13px] text-muted">
              {minimum !== undefined && t('bid.minimumAndStep', { minimum: fmt(minimum), step: fmt(STEP_MINOR) })}
            </p>
          </div>

          <div className="grid grid-cols-3 gap-2">
            {QUICK_ADDS_MINOR.map((add) => (
              <Button
                key={add}
                type="button"
                variant="secondary"
                className="rounded-[10px] px-2 text-sm"
                onClick={() => edit(String(Math.min(base + add, MAX_BID_MINOR) / 100))}
              >
                +{fmt(add)}
              </Button>
            ))}
          </div>

          {message && (
            <p role="alert" className="text-sm text-error">
              {message === 'bid.error.tooLow' ? t(message, { minimum: minimum !== undefined ? fmt(minimum) : '' }) : t(message)}
            </p>
          )}
          {placed && !message && (
            <p role="status" className="text-sm font-semibold text-accent">
              {t('bid.placed')}
            </p>
          )}

          <Button type="submit" size="form" className="h-13.5 font-bold" disabled={isPlacing || !clock.open || minimum === undefined}>
            {t('bid.place')}
          </Button>
        </form>
      )}
      <BuyNow auction={auction} clock={clock} rates={rates} loginHref={loginHref} />
      <p className="text-[13px] text-muted">{t('auction.antiSniping')}</p>
    </aside>
  )
}
