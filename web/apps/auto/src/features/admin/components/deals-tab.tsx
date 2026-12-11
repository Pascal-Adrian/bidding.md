import { useState } from 'react'
import { Skeleton } from '@bidding/ui/components/skeleton'
import { useGetDealsQuery } from '@/features/admin/api/admin-api'
import { DealDetail } from '@/features/admin/components/deal-detail'
import { ListRow, MasterDetail } from '@/features/admin/components/master-detail'
import type { AdminDeal } from '@/features/admin/types/admin'
import { dealChip, personName } from '@/features/admin/utils/format'
import { useNow } from '@/hooks/use-now'
import { t } from '@/lib/i18n'

const DAY = 86_400_000
const DEAL_DAYS = 7 // checkout's deadline after a win

// dealLine is the line under a deal's title: the parties, and how far the deal is.
function dealLine(d: AdminDeal, now: number): string {
  const parties = `${personName(d.buyer)} ↔ ${personName(d.seller)}`
  if (d.status === 'reported') {
    return `${parties} · ${t('admin.deal.reports', { count: d.reports })}`
  }
  if (d.status === 'negotiation') {
    return `${parties} · ${t('admin.deal.negotiating')}`
  }
  if (d.deadlineAt && d.status !== 'resolved') {
    const left = Math.ceil((Date.parse(d.deadlineAt) - now) / DAY)
    return `${parties} · ${t('admin.deal.day', { day: DEAL_DAYS - left + 1, total: DEAL_DAYS })}`
  }
  return parties
}

// DealsTab is "Finished auctions": every deal thread with its status, and the selected deal.
export function DealsTab({ moderatorId }: { moderatorId: string }) {
  const { data: deals, isLoading, isError } = useGetDealsQuery()
  const [selectedId, setSelectedId] = useState<string>()
  const [open, setOpen] = useState(false)
  const now = useNow(60_000).getTime() // the "day N of 7" lines move once a minute at most

  if (isLoading) {
    return <Skeleton className="mt-4 h-60 w-full" />
  }
  if (isError || !deals) {
    return <p className="mt-4 text-muted">{t('admin.loadError')}</p>
  }

  const selected = deals.find((d) => d.threadId === selectedId) ?? deals[0]

  return (
    <MasterDetail
      showDetail={open}
      onBack={() => setOpen(false)}
      list={
        deals.length === 0 ? (
          <p className="py-4 text-muted">{t('admin.deal.empty')}</p>
        ) : (
          <ul aria-label={t('admin.tab.deals')}>
            {deals.map((d) => (
              <ListRow
                key={d.threadId}
                title={d.title}
                sub={dealLine(d, now)}
                chip={{ label: t(dealChip[d.status].label), kind: dealChip[d.status].kind }}
                selected={d.threadId === selected?.threadId}
                onSelect={() => {
                  setSelectedId(d.threadId)
                  setOpen(true)
                }}
              />
            ))}
          </ul>
        )
      }
      detail={selected && <DealDetail key={selected.threadId} deal={selected} moderatorId={moderatorId} />}
    />
  )
}
