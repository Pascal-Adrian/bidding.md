import { useParams } from 'react-router'
import { AppShell } from '@/components/layout/app-shell'
import { useHeaderParts } from '@/app/hooks/use-header-parts'
import { SellPage } from '@/features/sell-car/components/sell-page'

// SellRoute is /sell (a new listing) and /sell/:listingId (a saved draft or rejected listing),
// behind RequireAuth. One route with an optional segment, so the page stays mounted when the
// first save moves it from /sell to /sell/<id>. Immersive on phone: the form has its own back
// link and a fixed footer bar instead of the bottom nav.
export function SellRoute() {
  const { listingId } = useParams()
  const { account, hasUnread } = useHeaderParts()
  return (
    <AppShell account={account} hasUnread={hasUnread} activeNav="sell" immersive>
      <SellPage listingId={listingId} />
    </AppShell>
  )
}
