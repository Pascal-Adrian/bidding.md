import { useParams } from 'react-router'
import { useHeaderParts } from '@/app/hooks/use-header-parts'
import { AppShell } from '@/components/layout/app-shell'
import { DealPage } from '@/features/deals/components/deal-page'

// DealRoute is /deals/:auctionId (behind RequireAuth): completing the sale, for the buyer and
// the seller. Reached from My activity (Complete, See steps) and from notifications.
export function DealRoute() {
  const { auctionId = '' } = useParams()
  const { account, hasUnread } = useHeaderParts()
  return (
    <AppShell account={account} hasUnread={hasUnread} activeNav="bids">
      <DealPage auctionId={auctionId} />
    </AppShell>
  )
}
