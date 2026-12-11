import { AUCTION_TIME_ZONE } from '@/lib/timer'

const timeFormat = new Intl.DateTimeFormat('en-GB', { hour: '2-digit', minute: '2-digit', timeZone: AUCTION_TIME_ZONE })
const dateFormat = new Intl.DateTimeFormat('en-GB', { day: 'numeric', month: 'long', timeZone: AUCTION_TIME_ZONE })

// "21:20", in Chișinău time like every time on the site.
export function formatTime(d: Date): string {
  return timeFormat.format(d)
}

// "11 December".
export function formatDay(d: Date): string {
  return dateFormat.format(d)
}
