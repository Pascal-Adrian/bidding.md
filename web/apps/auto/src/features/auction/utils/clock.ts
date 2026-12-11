import type { AuctionView } from '@/features/auction/types/auction'
import { t, type MessageKey } from '@/lib/i18n'
import { formatStart, formatTimer } from '@/lib/timer'

export type AuctionClock = {
  // What the page shows now. The server's phase lags a little at the start (AuctionStarted
  // isn't pushed over /ws yet) and at the end (AuctionEnded arrives after the scheduler runs),
  // so the clock also looks at the times.
  phase: 'upcoming' | 'live' | 'ended'
  label: MessageKey
  text: string
  // The bid controls are on: live and the end not reached on this device's clock.
  open: boolean
}

// auctionClock is the countdown of the live strip and the bid sheet (docs/design.md §3):
// "Starts Mon 18:00" before the start, "Ends in 01:47" (compact) while live, "Ended" after.
// Every anti-sniping extension moves endsAt in the cache, so the clock follows it.
export function auctionClock(auction: AuctionView, now: Date): AuctionClock {
  const startsAt = new Date(auction.startsAt)
  const endsAt = new Date(auction.endsAt)

  if (auction.phase === 'upcoming' && now < startsAt) {
    return { phase: 'upcoming', label: 'auction.startsIn', text: formatStart(startsAt), open: false }
  }
  if (auction.phase === 'ended') {
    return { phase: 'ended', label: 'auction.status', text: t('timer.ended'), open: false }
  }
  const timer = formatTimer({ startsAt, endsAt, now, compact: true })
  const open = now < endsAt
  return { phase: open ? 'live' : 'ended', label: open ? 'auction.endsIn' : 'auction.status', text: timer.text, open }
}
