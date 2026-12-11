import { describe, expect, it } from 'vitest'
import { formatStart, formatTimer } from '@/lib/timer'

// Wednesday 2026-12-09 12:00 in Chișinău (UTC+2 in winter).
const now = new Date('2026-12-09T10:00:00Z')
const started = new Date('2026-12-01T10:00:00Z')
const after = (ms: number) => new Date(now.getTime() + ms)

const s = 1000
const m = 60 * s
const h = 60 * m
const d = 24 * h

describe('formatTimer', () => {
  const cases = [
    { name: 'live, hours left', endsAt: after(14 * m + 32 * s), want: '00:14:32', tone: 'urgent', clock: true },
    { name: 'live, just under a day', endsAt: after(23 * h + 59 * m + 59 * s), want: '23:59:59', tone: 'urgent', clock: true },
    { name: 'rounds a part second up', endsAt: after(500), want: '00:00:01', tone: 'urgent', clock: true },
    { name: 'exactly one day', endsAt: after(d), want: '1d 0h', tone: 'dark', clock: false },
    { name: 'one day and some hours', endsAt: after(d + 6 * h + 30 * m), want: '1d 6h', tone: 'dark', clock: false },
    { name: 'two days', endsAt: after(2 * d + 5 * h), want: '2 days', tone: 'dark', clock: false },
    { name: 'four days', endsAt: after(4 * d), want: '4 days', tone: 'dark', clock: false },
    { name: 'ended', endsAt: after(0), want: 'Ended', tone: 'dark', clock: false },
    { name: 'ended long ago', endsAt: after(-h), want: 'Ended', tone: 'dark', clock: false },
  ] as const

  it.each(cases)('$name → $want', ({ endsAt, want, tone, clock }) => {
    expect(formatTimer({ startsAt: started, endsAt, now })).toEqual({ text: want, tone, clock })
  })

  it('drops the hours under 1 h when compact (auction page)', () => {
    expect(formatTimer({ startsAt: started, endsAt: after(14 * m + 32 * s), now, compact: true }).text).toBe('14:32')
    expect(formatTimer({ startsAt: started, endsAt: after(2 * h + 5 * s), now, compact: true }).text).toBe('02:00:05')
  })

  it('shows the start day and time before the auction starts', () => {
    const startsAt = new Date('2026-12-14T16:00:00Z') // Monday 18:00 in Chișinău
    expect(formatTimer({ startsAt, endsAt: after(10 * d), now })).toEqual({
      text: 'Mon 18:00',
      tone: 'dark',
      clock: false,
    })
  })
})

describe('formatStart', () => {
  const cases = [
    { name: 'winter time (UTC+2)', date: '2026-12-16T17:00:00Z', want: 'Wed 19:00' },
    { name: 'summer time (UTC+3)', date: '2026-07-06T15:00:00Z', want: 'Mon 18:00' },
    { name: 'midnight is 00, not 24', date: '2026-12-13T22:00:00Z', want: 'Mon 00:00' },
    { name: 'crosses the day in Moldovan time', date: '2026-12-14T23:30:00Z', want: 'Tue 01:30' },
  ]

  it.each(cases)('$name', ({ date, want }) => {
    expect(formatStart(new Date(date))).toBe(want)
  })
})
