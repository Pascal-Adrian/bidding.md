import { t } from '@/lib/i18n'

// Auctions run on Moldovan time; start times are shown in it wherever the viewer is.
export const AUCTION_TIME_ZONE = 'Europe/Chisinau'

const SECOND = 1000
const MINUTE = 60 * SECOND
const HOUR = 60 * MINUTE
const DAY = 24 * HOUR

export type TimerTone = 'urgent' | 'dark'

export type TimerText = {
  text: string
  // urgent → blue badge (live, ends in < 24 h); dark → dark badge (everything else).
  tone: TimerTone
  // true when the text is a clock (HH:MM:SS / MM:SS), shown in JetBrains Mono.
  clock: boolean
}

type TimerInput = {
  startsAt: Date
  endsAt: Date
  now: Date
  // The auction page drops the hours under 1 h (MM:SS); listing cards always show HH:MM:SS.
  compact?: boolean
}

const startFormat = new Intl.DateTimeFormat('en-US', {
  weekday: 'short',
  hour: '2-digit',
  minute: '2-digit',
  hourCycle: 'h23',
  timeZone: AUCTION_TIME_ZONE,
})

// formatStart formats a start time as "Mon 18:00" in Moldovan time.
export function formatStart(date: Date): string {
  const parts = Object.fromEntries(startFormat.formatToParts(date).map((p) => [p.type, p.value]))
  return `${parts.weekday} ${parts.hour}:${parts.minute}`
}

const pad = (n: number) => String(n).padStart(2, '0')

// formatTimer builds the timer text of docs/design.md §3:
//   not started       → start day + time, "Mon 18:00", dark;
//   live, < 24 h left → "HH:MM:SS" ("MM:SS" under 1 h when compact), blue;
//   live, < 2 days    → "1d 6h", dark;
//   live, ≥ 2 days    → "2 days", "4 days", dark;
//   ended             → "Ended", dark.
export function formatTimer({ startsAt, endsAt, now, compact = false }: TimerInput): TimerText {
  if (now < startsAt) {
    return { text: formatStart(startsAt), tone: 'dark', clock: false }
  }

  const left = endsAt.getTime() - now.getTime()
  if (left <= 0) {
    return { text: t('timer.ended'), tone: 'dark', clock: false }
  }

  if (left < DAY) {
    // Round up, so "00:00:01" shows until the very end instead of an early "00:00:00".
    const total = Math.ceil(left / SECOND)
    const hours = Math.floor(total / 3600)
    const minutes = Math.floor((total % 3600) / 60)
    const seconds = total % 60
    const text =
      compact && hours === 0 ? `${pad(minutes)}:${pad(seconds)}` : `${pad(hours)}:${pad(minutes)}:${pad(seconds)}`
    return { text, tone: 'urgent', clock: true }
  }

  const days = Math.floor(left / DAY)
  if (days < 2) {
    const hours = Math.floor((left % DAY) / HOUR)
    return { text: t('timer.dayHours', { days, hours }), tone: 'dark', clock: false }
  }
  return { text: t('timer.days', { count: days }), tone: 'dark', clock: false }
}

const agoFormat = new Intl.RelativeTimeFormat('en', { numeric: 'auto' })

// formatAgo is how long ago something happened, for bid rows: "now", "3 minutes ago",
// "2 hours ago", "yesterday".
export function formatAgo(date: Date, now: Date): string {
  const seconds = Math.round((date.getTime() - now.getTime()) / SECOND)
  if (seconds > -45) {
    return agoFormat.format(0, 'second')
  }
  const minutes = Math.round(seconds / 60)
  if (minutes > -60) {
    return agoFormat.format(minutes, 'minute')
  }
  const hours = Math.round(minutes / 60)
  if (hours > -24) {
    return agoFormat.format(hours, 'hour')
  }
  return agoFormat.format(Math.round(hours / 24), 'day')
}
