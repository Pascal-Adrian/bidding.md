import { useState } from 'react'
import { Link } from 'react-router'
import { Minus, Plus } from 'lucide-react'
import { Button } from '@bidding/ui/components/button'
import { Sheet, SheetContent, SheetDescription, SheetHeader, SheetTitle } from '@bidding/ui/components/sheet'
import { usePlaceBid } from '@/features/auction/hooks/use-place-bid'
import type { AuctionView, BidHistory } from '@/features/auction/types/auction'
import { MAX_BID_MINOR, QUICK_ADDS_MINOR, STEP_MINOR } from '@/features/auction/utils/bid'
import type { AuctionClock } from '@/features/auction/utils/clock'
import { bidPrice, price } from '@/features/auction/utils/price'
import { t } from '@/lib/i18n'
import { formatAmount, type Rates } from '@/lib/money'

type BidSheetProps = {
  auction: AuctionView
  history?: BidHistory
  clock: AuctionClock
  rates?: Rates
  // Set when nobody is logged in: the button goes to the login page and comes back here.
  loginHref?: string
}

// BidBar + BidSheet (docs/design.md §4, phone only): a fixed bar with the minimum bid and
// "Place bid"; the button opens a bottom sheet with a ±€100 stepper (never below the minimum),
// quick +€100 / +€250 / +€500, the anti-sniping note and "Confirm €…".
export function BidSheet({ auction, history, clock, rates, loginHref }: BidSheetProps) {
  const [open, setOpen] = useState(false)
  const minimum = history?.minimumBid
  const min = minimum !== undefined ? bidPrice(minimum, auction.currency, rates) : undefined

  return (
    <div className="fixed inset-x-0 bottom-0 z-40 flex items-center gap-3 border-t border-line bg-bg px-4 pt-3 pb-[calc(1.125rem+env(safe-area-inset-bottom))] md:hidden">
      <div className="flex-1 leading-tight">
        <p className="text-xs text-muted">{t('bid.minimum')}</p>
        <p className="text-xl font-extrabold tabular-nums">{min?.main ?? '…'}</p>
        {min?.sub && <p className="text-xs text-muted">{min.sub}</p>}
      </div>
      {loginHref ? (
        <Button asChild className="h-13 px-7 text-base font-bold">
          <Link to={loginHref}>{t('bid.logIn')}</Link>
        </Button>
      ) : (
        <Button
          className="h-13 px-7 text-base font-bold"
          disabled={!clock.open || minimum === undefined}
          onClick={() => setOpen(true)}
        >
          {t('bid.place')}
        </Button>
      )}

      <Sheet open={open} onOpenChange={setOpen}>
        <SheetContent>
          {/* Radix unmounts the content when closed: each opening starts at the minimum. */}
          {minimum !== undefined && (
            <SheetForm
              auction={auction}
              minimum={minimum}
              clock={clock}
              rates={rates}
              onPlaced={() => setOpen(false)}
            />
          )}
        </SheetContent>
      </Sheet>
    </div>
  )
}

type SheetFormProps = {
  auction: AuctionView
  minimum: number
  clock: AuctionClock
  rates?: Rates
  onPlaced: () => void
}

function SheetForm({ auction, minimum, clock, rates, onPlaced }: SheetFormProps) {
  // The chosen amount; null = the minimum. A live bid can raise the minimum above it, so the
  // amount shown is never below the current minimum.
  const [chosen, setChosen] = useState<number | null>(null)
  const amount = Math.max(chosen ?? minimum, minimum)
  const { place, isPlacing, errorKey } = usePlaceBid(auction)
  const shown = bidPrice(amount, auction.currency, rates)
  const current = price(auction.highBid ?? auction.startPrice, auction.currency, rates)
  const set = (next: number) => setChosen(Math.min(Math.max(next, minimum), MAX_BID_MINOR))
  const step = formatAmount({ amountMinor: STEP_MINOR, currency: auction.currency })

  return (
    <form
      className="flex flex-col gap-3.5 px-4 pt-2.5 pb-[calc(1.375rem+env(safe-area-inset-bottom))]"
      onSubmit={async (event) => {
        event.preventDefault()
        if (await place(amount)) {
          onPlaced()
        }
      }}
    >
      <span className="h-1 w-10 self-center rounded-full bg-line-strong" aria-hidden />
      <SheetHeader className="flex-row items-baseline justify-between gap-2 p-0">
        <SheetTitle className="text-xl font-extrabold tracking-[-0.02em]">{t('bid.yours')}</SheetTitle>
        <SheetDescription className="text-[13px] text-muted">
          {t('bid.current', { amount: current.main })} ·{' '}
          <span className="font-mono text-accent">{clock.text}</span>
        </SheetDescription>
      </SheetHeader>

      <div className="flex items-center gap-2.5">
        <Button
          type="button"
          variant="outline"
          aria-label={t('bid.decrease', { step })}
          disabled={amount <= minimum}
          onClick={() => set(amount - STEP_MINOR)}
          className="h-15 w-13.5 px-0"
        >
          <Minus className="size-5" aria-hidden />
        </Button>
        <output
          aria-live="polite"
          aria-label={t('bid.yours')}
          className="flex h-15 flex-1 flex-col items-center justify-center rounded-xl border-2 border-accent leading-[1.15]"
        >
          <span className="text-[26px] font-extrabold tabular-nums">{shown.main}</span>
          {shown.sub && <span className="text-xs text-muted">{shown.sub}</span>}
        </output>
        <Button
          type="button"
          variant="outline"
          aria-label={t('bid.increase', { step })}
          onClick={() => set(amount + STEP_MINOR)}
          className="h-15 w-13.5 px-0"
        >
          <Plus className="size-5" aria-hidden />
        </Button>
      </div>

      <div className="grid grid-cols-3 gap-2">
        {QUICK_ADDS_MINOR.map((add) => (
          <Button key={add} type="button" variant="secondary" className="rounded-[10px] text-sm" onClick={() => set(amount + add)}>
            +{formatAmount({ amountMinor: add, currency: auction.currency })}
          </Button>
        ))}
      </div>

      <p className="text-[13px] text-muted">{t('auction.antiSniping')}</p>
      {errorKey && (
        <p role="alert" className="text-sm text-error">
          {t(errorKey)}
        </p>
      )}
      <Button type="submit" size="form" className="h-13.5 font-bold" disabled={isPlacing || !clock.open}>
        {t('bid.confirm', { amount: formatAmount({ amountMinor: amount, currency: auction.currency }) })}
      </Button>
    </form>
  )
}
