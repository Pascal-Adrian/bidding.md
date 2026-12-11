import { useSearchParams } from 'react-router'
import { useHeaderParts } from '@/app/hooks/use-header-parts'
import { AppShell } from '@/components/layout/app-shell'
import { ActivityPage } from '@/features/activity/components/activity-page'
import { ACTIVITY_TABS, type ActivityTab } from '@/features/activity/types/activity'

// ActivityRoute is /activity (behind RequireAuth). The tab is ?tab=bids|cars|watching (bids by
// default), so the bottom nav's Watching and Bids are two links to the same page.
export function ActivityRoute() {
  const [searchParams, setSearchParams] = useSearchParams()
  const raw = searchParams.get('tab')
  const tab: ActivityTab = ACTIVITY_TABS.includes(raw as ActivityTab) ? (raw as ActivityTab) : 'bids'
  const { account, hasUnread } = useHeaderParts()

  return (
    <AppShell account={account} hasUnread={hasUnread} activeNav={tab === 'watching' ? 'watching' : 'bids'}>
      <ActivityPage
        tab={tab}
        onTabChange={(next) => setSearchParams(next === 'bids' ? {} : { tab: next }, { replace: true })}
      />
    </AppShell>
  )
}
