import { useLocation, useParams } from 'react-router'
import { AppShell } from '@/components/layout/app-shell'
import { useHeaderParts } from '@/app/hooks/use-header-parts'
import { useGetMeQuery } from '@/features/auth/api/auth-api'
import { AuctionPage } from '@/features/auction/components/auction-page'

// AuctionRoute composes the auction page: the app shell (immersive on phone: the page draws
// its own back button and bid bar), the account link, and whether the viewer may bid. Only a
// 401 from /auth/me means "not logged in"; while it loads, the bid buttons stay buttons and the
// API answers if the session is gone.
export function AuctionRoute() {
  const { auctionId = '' } = useParams()
  const location = useLocation()
  const { error } = useGetMeQuery()
  const { account, hasUnread } = useHeaderParts()
  const anonymous = error !== undefined && 'status' in error && error.status === 401
  const loginHref = anonymous
    ? `/login?redirectTo=${encodeURIComponent(location.pathname + location.search)}`
    : undefined

  return (
    <AppShell account={account} hasUnread={hasUnread} immersive>
      <AuctionPage auctionId={auctionId} loginHref={loginHref} />
    </AppShell>
  )
}
