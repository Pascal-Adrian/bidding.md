import { skipToken } from '@reduxjs/toolkit/query'
import { useGetUnreadCountQuery } from '@/features/notifications/api/notifications-api'

// There is no WebSocket push for notifications yet, so the bell's dot is polled once a minute
// (and refetched when the tab regains focus). Visitors without a session skip the request.
export function useHasUnread(loggedIn: boolean): boolean {
  const { data } = useGetUnreadCountQuery(loggedIn ? undefined : skipToken, { pollingInterval: 60_000 })
  return (data ?? 0) > 0
}
