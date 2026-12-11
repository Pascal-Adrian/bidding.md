import { describe, expect, it } from 'vitest'
import { durationOf, proposedSchedule } from '@/features/sell-car/utils/schedule'

describe('proposedSchedule', () => {
  it.each([
    // [now, days, startsAt, endsAt] — Chișinău is UTC+2 in winter, UTC+3 in summer.
    ['winter', '2026-12-10T12:00:00Z', 7, '2026-12-11T16:00:00.000Z', '2026-12-18T16:00:00.000Z'],
    ['late evening, already tomorrow in Chișinău', '2026-12-10T22:30:00Z', 7, '2026-12-12T16:00:00.000Z', '2026-12-19T16:00:00.000Z'],
    ['summer', '2026-07-01T09:00:00Z', 10, '2026-07-02T15:00:00.000Z', '2026-07-12T15:00:00.000Z'],
    ['across the change to summer time', '2027-03-24T10:00:00Z', 7, '2027-03-25T16:00:00.000Z', '2027-04-01T15:00:00.000Z'],
    ['month end', '2026-12-30T10:00:00Z', 14, '2026-12-31T16:00:00.000Z', '2027-01-14T16:00:00.000Z'],
  ] as const)('%s', (_name, now, days, startsAt, endsAt) => {
    const s = proposedSchedule(days, new Date(now))
    expect(s.startsAt.toISOString()).toBe(startsAt)
    expect(s.endsAt.toISOString()).toBe(endsAt)
  })
})

describe('durationOf', () => {
  it('reads an offered duration back, else 7', () => {
    expect(durationOf('2026-12-11T16:00:00Z', '2026-12-21T16:00:00Z')).toBe(10)
    expect(durationOf('2027-03-25T16:00:00Z', '2027-04-08T15:00:00Z')).toBe(14)
    expect(durationOf('2026-12-11T16:00:00Z', '2026-12-14T16:00:00Z')).toBe(7)
    expect(durationOf(undefined, undefined)).toBe(7)
  })
})
