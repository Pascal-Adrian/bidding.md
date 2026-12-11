import { useHeaderParts } from '@/app/hooks/use-header-parts'
import { AppShell } from '@/components/layout/app-shell'
import { NotificationsPage } from '@/features/notifications/components/notifications-page'

// NotificationsRoute is /notifications (behind RequireAuth), opened from the header's bell.
export function NotificationsRoute() {
  const { account, hasUnread } = useHeaderParts()
  return (
    <AppShell account={account} hasUnread={hasUnread}>
      <NotificationsPage />
    </AppShell>
  )
}
