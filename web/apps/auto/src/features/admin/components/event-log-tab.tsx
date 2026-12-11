import { Button } from '@bidding/ui/components/button'
import { Skeleton } from '@bidding/ui/components/skeleton'
import { useGetEventsInfiniteQuery } from '@/features/admin/api/admin-api'
import { eventDetails, formatLogTime } from '@/features/admin/utils/format'
import { useNow } from '@/hooks/use-now'
import { t } from '@/lib/i18n'

// EventLogTab is the event log: every event published on the bus, newest first (the admin
// module's subscriber stores them). Mono time, the event's name in accent, its fields.
export function EventLogTab() {
  const { data, isLoading, isError, hasNextPage, fetchNextPage, isFetchingNextPage, refetch } = useGetEventsInfiniteQuery()
  const now = useNow(60_000)
  const events = data?.pages.flatMap((p) => p.events) ?? []

  return (
    <div className="mt-4">
      <div className="mb-1 flex items-center justify-between gap-3">
        <p className="text-[13px] text-muted">{t('admin.log.note')}</p>
        <Button variant="ghost" className="text-sm" onClick={() => void refetch()}>
          {t('admin.log.refresh')}
        </Button>
      </div>
      {isLoading ? (
        <Skeleton className="h-60 w-full" />
      ) : isError ? (
        <p className="text-muted">{t('admin.loadError')}</p>
      ) : events.length === 0 ? (
        <p className="py-4 text-muted">{t('admin.log.empty')}</p>
      ) : (
        <ol aria-label={t('admin.tab.log')}>
          {events.map((e) => (
            <li key={e.id} className="flex flex-wrap items-baseline gap-x-3 gap-y-0.5 border-b border-line-soft py-2.5 text-sm" title={JSON.stringify(e.payload)}>
              <time dateTime={e.loggedAt} className="flex-none font-mono text-[12px] text-muted md:w-30">
                {formatLogTime(e.loggedAt, now)}
              </time>
              <span className="flex-none font-mono text-[13px] font-bold text-accent md:min-w-60">{e.name}</span>
              <span className="min-w-0 flex-1 basis-full break-words text-ink-2 md:basis-45">{eventDetails(e)}</span>
            </li>
          ))}
        </ol>
      )}
      {hasNextPage && (
        <Button variant="outline" className="mt-4" disabled={isFetchingNextPage} onClick={() => void fetchNextPage()}>
          {t('common.showMore')}
        </Button>
      )}
    </div>
  )
}
