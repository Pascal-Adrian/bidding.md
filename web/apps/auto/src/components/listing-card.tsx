import type { ComponentProps } from 'react'
import { Link } from 'react-router'
import { Car, Clock, Heart } from 'lucide-react'
import { Skeleton } from '@bidding/ui/components/skeleton'
import { cn } from '@bidding/ui/lib/utils'
import { formatLocation } from '@/config/regions'
import { formatEur, formatMdlApprox, type Rates } from '@/lib/money'
import { t, type MessageKey } from '@/lib/i18n'
import { formatTimer, type TimerText } from '@/lib/timer'

// ListingCardData is what the card shows: a search result (SearchCard in features/search fits it)
// or the sell form's preview. Times are ISO strings; priceEur is EUR cents.
export type ListingCardData = {
  auctionId: string | null // the auction page; null = nothing to open (approved a moment ago, preview)
  title: string
  highlights: string
  region: string
  sector: string
  photoUrl: string | null
  status: 'live' | 'ending_today' | 'upcoming' | 'results'
  startsAt: string | null
  endsAt: string | null
  priceEur: number
  priceIsBid: boolean
  noReserve: boolean
}

type ListingCardProps = {
  card: ListingCardData
  // The list's clock (useNow), so every countdown ticks together.
  now: Date
  // Without rates (still loading, or BNM unavailable) the price badge shows EUR only.
  rates?: Rates
  watched?: boolean
  // The heart shows only with a handler (logged-in visitors; anonymous ones have no watchlist).
  onToggleWatch?: () => void
}

// cardTimer picks the timer badge text (docs/design.md §3) and, for screen readers, what the
// text means. Search returns no times for an approved listing whose auction isn't scheduled
// yet: it shows "Soon".
function cardTimer(card: ListingCardData, now: Date): TimerText & { label?: MessageKey } {
  if (card.status === 'results') {
    return { text: t('timer.ended'), tone: 'dark', clock: false }
  }
  if (!card.startsAt || !card.endsAt) {
    return { text: t('timer.soon'), tone: 'dark', clock: false }
  }
  const startsAt = new Date(card.startsAt)
  const timer = formatTimer({ startsAt, endsAt: new Date(card.endsAt), now })
  return { ...timer, label: now < startsAt ? 'card.starts' : 'card.endsIn' }
}

// The two photo badges share this look: 34 px, radius 8, dark glass.
const badge = 'flex h-8.5 items-center rounded-lg px-2.5 leading-none text-white backdrop-blur-[10px]'

// ListingCard (docs/design.md §4), shared by the auctions list and the sell form's preview: photo with the timer, watch and price badges, then title
// (+ "No reserve" tag), seller highlights and location. Same component on every breakpoint;
// the grid around it changes. Photo and text both link to the auction page (once it exists).
export function ListingCard({ card, now, rates, watched = false, onToggleWatch }: ListingCardProps) {
  // A listing approved a moment ago has no auction yet: nothing to open.
  const href = card.auctionId ? `/auctions/${card.auctionId}` : undefined
  const timer = cardTimer(card, now)

  return (
    <article>
      <div className="relative">
        <MaybeLink
          to={href}
          aria-label={card.title}
          tabIndex={-1}
          className="flex h-56.5 items-center justify-center overflow-hidden rounded-xl bg-placeholder md:aspect-4/3 md:h-auto"
        >
          {card.photoUrl ? (
            <img src={card.photoUrl} alt="" loading="lazy" className="size-full object-cover" />
          ) : (
            <Car className="size-11 text-muted/60" strokeWidth={1.4} aria-hidden />
          )}
        </MaybeLink>

        <span
          data-tone={timer.tone}
          className={cn(
            badge,
            'absolute top-2.5 left-2.5 gap-1.5 font-mono text-[13px] font-bold',
            timer.tone === 'urgent' ? 'bg-[rgba(24,71,232,.9)]' : 'bg-[rgba(11,13,18,.82)]',
          )}
        >
          <Clock className="size-3.5 flex-none" strokeWidth={2.4} aria-hidden />
          {timer.label && <span className="sr-only">{t(timer.label)} </span>}
          <span>{timer.text}</span>
        </span>

        {onToggleWatch && (
          <button
            type="button"
            onClick={onToggleWatch}
            aria-pressed={watched}
            aria-label={t('card.watch')}
            className="group absolute top-1.25 right-1.25 flex size-11 cursor-pointer items-center justify-center rounded-full outline-none"
          >
            <span className="flex size-8.5 items-center justify-center rounded-full bg-white/92 backdrop-blur-[10px] group-focus-visible:ring-[3px] group-focus-visible:ring-accent/40">
              <Heart className={cn('size-4.25 text-accent', watched && 'fill-accent')} strokeWidth={2} aria-hidden />
            </span>
          </button>
        )}

        <span className={cn(badge, 'absolute bottom-2.5 left-2.5 gap-2 whitespace-nowrap tabular-nums bg-[rgba(11,13,18,.82)]')}>
          <span className="sr-only">{t(card.priceIsBid ? 'card.currentBid' : 'card.startPrice')} </span>
          <span className="text-[15px] font-bold">{formatEur(card.priceEur)}</span>
          {rates && <span className="text-xs text-on-dark-muted">{formatMdlApprox(card.priceEur, rates)}</span>}
        </span>
      </div>

      <MaybeLink to={href} className="flex flex-col gap-0.5 pt-2.5 hover:text-inherit">
        <span className="flex flex-wrap items-center gap-2">
          <span className="text-[17px] font-bold tracking-[-0.01em] lg:text-base">{card.title}</span>
          {card.noReserve && (
            <span className="inline-flex h-5.5 items-center rounded-md bg-accent-soft px-2 text-xs leading-none font-semibold whitespace-nowrap text-accent">
              {t('card.noReserve')}
            </span>
          )}
        </span>
        {card.highlights && <span className="text-[15px] text-ink-2">{card.highlights}</span>}
        <span className="text-[13px] text-muted">{formatLocation(card.region, card.sector)}</span>
      </MaybeLink>
    </article>
  )
}

// MaybeLink is a Link when there is somewhere to go, else a plain block with the same look.
function MaybeLink({ to, children, ...props }: Omit<ComponentProps<typeof Link>, 'to'> & { to?: string }) {
  if (to) {
    return (
      <Link to={to} {...props}>
        {children}
      </Link>
    )
  }
  return <div className={props.className}>{children}</div>
}

// ListingCardSkeleton has the card's shape while the list loads.
export function ListingCardSkeleton() {
  return (
    <div aria-hidden>
      <Skeleton className="h-56.5 rounded-xl md:aspect-4/3 md:h-auto" />
      <Skeleton className="mt-3 h-4.5 w-4/5" />
      <Skeleton className="mt-2 h-4 w-3/5" />
      <Skeleton className="mt-2 h-3.5 w-2/5" />
    </div>
  )
}
