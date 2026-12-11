import type { AdminDeal, AdminUser, DealStatus, LoggedEvent } from '@/features/admin/types/admin'
import { t, type MessageKey } from '@/lib/i18n'
import { AUCTION_TIME_ZONE } from '@/lib/timer'

export type ChipKind = 'neutral' | 'soft' | 'dark'

// chipStyles are the status chips of the moderation screens (docs/design.md §4 My activity
// chips): neutral surface, accent-soft, dark ink.
export const chipStyles: Record<ChipKind, string> = {
  neutral: 'bg-surface text-ink-2',
  soft: 'bg-accent-soft text-accent',
  dark: 'bg-ink text-white',
}

export const dealChip: Record<DealStatus, { label: MessageKey; kind: ChipKind }> = {
  in_progress: { label: 'admin.deal.status.in_progress', kind: 'soft' },
  reported: { label: 'admin.deal.status.reported', kind: 'dark' },
  overdue: { label: 'admin.deal.status.overdue', kind: 'dark' },
  negotiation: { label: 'admin.deal.status.negotiation', kind: 'neutral' },
  backed_out: { label: 'admin.deal.status.backed_out', kind: 'dark' },
  resolved: { label: 'admin.deal.status.resolved', kind: 'soft' },
}

// needsModerator: the deals counted in the "Finished auctions · N" tab.
export function needsModerator(d: AdminDeal): boolean {
  return d.status === 'reported' || d.status === 'overdue' || d.status === 'backed_out'
}

// personName is how moderators see a user: the display name, or the email until one is set.
export function personName(p: { name: string; email: string }): string {
  return p.name || p.email
}

// initials: "Andrei Nistor" → "AN", "ion@example.md" → "I".
export function initials(text: string): string {
  const words = text.split(/[\s@.]+/).filter(Boolean)
  const first = words[0]?.[0] ?? '?'
  const second = text.includes('@') ? '' : (words[1]?.[0] ?? '')
  return (first + second).toUpperCase()
}

const dateTimeFormat = new Intl.DateTimeFormat('en-GB', {
  day: 'numeric',
  month: 'short',
  hour: '2-digit',
  minute: '2-digit',
  timeZone: AUCTION_TIME_ZONE,
})
const monthYearFormat = new Intl.DateTimeFormat('en-GB', { month: 'short', year: 'numeric', timeZone: AUCTION_TIME_ZONE })
const clockFormat = new Intl.DateTimeFormat('en-GB', {
  hour: '2-digit',
  minute: '2-digit',
  second: '2-digit',
  timeZone: AUCTION_TIME_ZONE,
})
const dayFormat = new Intl.DateTimeFormat('en-GB', { day: 'numeric', month: 'short', timeZone: AUCTION_TIME_ZONE })

// "4 Dec, 21:14", in Chișinău time like every time on the site.
export function formatDateTime(iso: string): string {
  return dateTimeFormat.format(new Date(iso))
}

// "Nov 2026".
export function formatMonthYear(iso: string): string {
  return monthYearFormat.format(new Date(iso))
}

// The event log's time column: "22:10:03", with the day in front when it isn't today.
export function formatLogTime(iso: string, now: Date): string {
  const d = new Date(iso)
  const time = clockFormat.format(d)
  return dayFormat.format(d) === dayFormat.format(now) ? time : `${dayFormat.format(d)} ${time}`
}

// userSummary is the line under a name in the users list: verification and deal history.
export function userSummary(u: AdminUser): string {
  const parts: string[] = []
  if (u.emailVerified && u.phoneVerified) {
    parts.push(t('admin.users.bothConfirmed'))
  } else if (u.emailVerified) {
    parts.push(t('admin.users.emailConfirmed'))
  } else if (u.phoneVerified) {
    parts.push(t('admin.users.phoneConfirmed'))
  } else {
    parts.push(t('admin.users.notConfirmed'))
  }
  parts.push(t('admin.users.purchases', { count: u.purchases }))
  parts.push(t('admin.users.sales', { count: u.sales }))
  if (u.backedOut > 0) {
    parts.push(t('admin.users.backedOut', { count: u.backedOut }))
  }
  return parts.join(' · ')
}

const UUID = /^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$/i
const ISO_TIME = /^\d{4}-\d\d-\d\dT/

// eventDetails turns an event's payload into the log's details line: each set field as
// "Name value", IDs shortened to their first 8 characters and times formatted, zero values
// (empty strings, 0, false, Go's zero time) left out. The full payload is in the row's title.
export function eventDetails(e: LoggedEvent): string {
  const parts: string[] = []
  for (const [key, value] of Object.entries(e.payload)) {
    if (value === '' || value === 0 || value === false || value === null || value === undefined) {
      continue
    }
    let text: string
    if (typeof value === 'string' && UUID.test(value)) {
      text = value.slice(0, 8)
    } else if (typeof value === 'string' && ISO_TIME.test(value)) {
      if (value.startsWith('0001-01-01')) {
        continue
      }
      text = formatDateTime(value)
    } else if (typeof value === 'object') {
      text = JSON.stringify(value)
    } else {
      text = String(value)
    }
    parts.push(`${key} ${text}`)
  }
  return parts.join(' · ')
}
