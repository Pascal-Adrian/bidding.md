import { AUCTION_TIME_ZONE } from '@/lib/timer'

// The auction window the form proposes, as catalog.DefaultSchedule does on the server: it starts
// at 18:00 Chișinău time tomorrow and ends at 18:00 local time `days` later (also across a
// daylight-saving change). The admin confirms or changes it on approval.
export const DURATIONS = [7, 10, 14] as const
export type Duration = (typeof DURATIONS)[number]

const START_HOUR = 18
const DAY_MS = 24 * 60 * 60 * 1000

const parts = new Intl.DateTimeFormat('en-US', {
  timeZone: AUCTION_TIME_ZONE,
  hourCycle: 'h23',
  year: 'numeric',
  month: 'numeric',
  day: 'numeric',
  hour: 'numeric',
  minute: 'numeric',
  second: 'numeric',
})

// wallClock reads the Chișinău wall-clock time of an instant, as if it were UTC.
function wallClock(ms: number): number {
  const p = Object.fromEntries(parts.formatToParts(ms).map((x) => [x.type, Number(x.value)]))
  return Date.UTC(p.year, p.month - 1, p.day, p.hour, p.minute, p.second)
}

// chisinauTime is the instant when Chișinău's clocks show y-m-d h:00. The offset is read at a
// first guess and applied once: exact except inside a DST jump (01:00–04:00), never at 18:00.
function chisinauTime(y: number, m: number, d: number, h: number): Date {
  const guess = Date.UTC(y, m, d, h)
  return new Date(guess - (wallClock(guess) - guess))
}

export function proposedSchedule(days: Duration, now: Date): { startsAt: Date; endsAt: Date } {
  const today = new Date(wallClock(now.getTime()))
  const [y, m, d] = [today.getUTCFullYear(), today.getUTCMonth(), today.getUTCDate()]
  return { startsAt: chisinauTime(y, m, d + 1, START_HOUR), endsAt: chisinauTime(y, m, d + 1 + days, START_HOUR) }
}

// durationOf reads a stored window back as one of the offered durations (7 if it is none).
export function durationOf(startsAt: string | undefined, endsAt: string | undefined): Duration {
  if (!startsAt || !endsAt) return 7
  const days = Math.round((Date.parse(endsAt) - Date.parse(startsAt)) / DAY_MS)
  return DURATIONS.find((d) => d === days) ?? 7
}
