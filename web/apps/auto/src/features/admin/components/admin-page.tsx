import { Tabs, TabsContent, TabsList, TabsTrigger } from '@bidding/ui/components/tabs'
import { useGetDealsQuery, useGetReviewQueueQuery } from '@/features/admin/api/admin-api'
import { DealsTab } from '@/features/admin/components/deals-tab'
import { EventLogTab } from '@/features/admin/components/event-log-tab'
import { ReviewTab } from '@/features/admin/components/review-tab'
import { UsersTab } from '@/features/admin/components/users-tab'
import { ADMIN_TABS, type AdminTab } from '@/features/admin/types/tabs'
import { needsModerator } from '@/features/admin/utils/format'
import { t } from '@/lib/i18n'

// AdminPage (docs/design.md §4 Admin — moderation): "Moderation" and four tabs. The counts are
// the listings waiting for review and the deals that need a moderator (reported or overdue).
export function AdminPage({
  tab,
  onTabChange,
  moderatorId,
}: {
  tab: AdminTab
  onTabChange: (tab: AdminTab) => void
  moderatorId: string
}) {
  const { data: queue } = useGetReviewQueueQuery()
  const { data: deals } = useGetDealsQuery()
  const counts: Partial<Record<AdminTab, number>> = {
    queue: queue?.length,
    deals: deals?.filter(needsModerator).length,
  }

  return (
    <>
      <h1 className="text-[28px] leading-[1.1] font-extrabold tracking-[-0.03em]">{t('admin.title')}</h1>
      <Tabs value={tab} onValueChange={(v) => onTabChange(v as AdminTab)} className="mt-3 gap-0">
        <TabsList variant="line" aria-label={t('admin.title')} className="-mx-4 gap-5.5 border-b border-line px-4 md:mx-0 md:px-0">
          {ADMIN_TABS.map((id) => (
            <TabsTrigger key={id} value={id} className="h-12 text-[15px]">
              {t(`admin.tab.${id}`)}
              {counts[id] !== undefined && <span> · {counts[id]}</span>}
            </TabsTrigger>
          ))}
        </TabsList>
        <TabsContent value="queue">
          <ReviewTab />
        </TabsContent>
        <TabsContent value="deals">
          <DealsTab moderatorId={moderatorId} />
        </TabsContent>
        <TabsContent value="users">
          <UsersTab moderatorId={moderatorId} />
        </TabsContent>
        <TabsContent value="log">
          <EventLogTab />
        </TabsContent>
      </Tabs>
    </>
  )
}
