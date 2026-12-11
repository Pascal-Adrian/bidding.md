import { useSearchParams } from 'react-router'
import { AdminPage } from '@/features/admin/components/admin-page'
import { AdminShell } from '@/features/admin/components/admin-shell'
import { ADMIN_TABS, type AdminTab } from '@/features/admin/types/tabs'
import { useGetMeQuery } from '@/features/auth/api/auth-api'

// AdminRoute is /admin (behind RequireAuth and RequireAdmin): the moderation screens. The tab
// is ?tab=queue|deals|users|log (queue by default).
export function AdminRoute() {
  const [searchParams, setSearchParams] = useSearchParams()
  const raw = searchParams.get('tab')
  const tab: AdminTab = ADMIN_TABS.includes(raw as AdminTab) ? (raw as AdminTab) : 'queue'
  const { data: me } = useGetMeQuery()

  return (
    <AdminShell moderatorName={me?.displayName || me?.email || ''}>
      <AdminPage
        tab={tab}
        moderatorId={me?.id ?? ''}
        onTabChange={(next) => setSearchParams(next === 'queue' ? {} : { tab: next }, { replace: true })}
      />
    </AdminShell>
  )
}
