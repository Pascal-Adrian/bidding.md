import { AccountLink } from '@/features/auth/components/account-link'
import { useGetMeQuery } from '@/features/auth/api/auth-api'
import { useHasUnread } from '@/features/notifications/hooks/use-has-unread'

// useHeaderParts composes the header pieces that come from features (the avatar link from auth,
// the bell's unread dot from notifications) for every route. loggedIn also decides who gets
// the watch hearts.
export function useHeaderParts() {
  const { data: me } = useGetMeQuery()
  const loggedIn = Boolean(me)
  const hasUnread = useHasUnread(loggedIn)
  return { account: <AccountLink />, hasUnread, loggedIn }
}
