import { describe, expect, it } from 'vitest'
import { eventDetails, formatLogTime, initials, personName } from '@/features/admin/utils/format'

describe('admin format', () => {
  it('shortens IDs, formats times and drops zero values in event details', () => {
    const details = eventDetails({
      id: 1,
      name: 'auction.ended',
      loggedAt: '2026-12-04T19:14:05Z',
      payload: {
        AuctionID: '1a2b3c4d-0000-4000-8000-000000000000',
        Amount: 1520000,
        ReserveMet: true,
        Note: '',
        Until: '0001-01-01T00:00:00Z',
        EndedAt: '2026-12-04T19:14:05Z',
      },
    })
    expect(details).toBe('AuctionID 1a2b3c4d · Amount 1520000 · ReserveMet true · EndedAt 4 Dec, 21:14')
  })

  it('shows the day in the log time only for older events', () => {
    const now = new Date('2026-12-11T10:00:00Z')
    expect(formatLogTime('2026-12-11T08:10:03Z', now)).toBe('10:10:03')
    expect(formatLogTime('2026-12-09T08:10:03Z', now)).toBe('9 Dec 10:10:03')
  })

  it('names users by display name, else email', () => {
    expect(personName({ name: 'Andrei N.', email: 'a@x.md' })).toBe('Andrei N.')
    expect(personName({ name: '', email: 'a@x.md' })).toBe('a@x.md')
    expect(initials('Andrei Nistor')).toBe('AN')
    expect(initials('ion@example.md')).toBe('I')
  })
})
