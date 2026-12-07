import { Button } from '@bidding/ui/components/button'
import { useGetHealthQuery } from '@/features/health/api/get-health'
import { t } from '@/lib/i18n'

// HealthStatus shows whether the backend and its database answer GET /api/health.
export function HealthStatus() {
  // currentData (not data): after a failed refetch, data still holds the last
  // successful response, which would keep showing "up" while the server is down.
  const { currentData, isFetching, isError, refetch } = useGetHealthQuery()

  let message = t('health.checking')
  if (!isFetching) {
    if (isError) message = t('health.down')
    else if (currentData?.status === 'ok') message = t('health.ok')
  }

  return (
    <div className="mt-8 flex flex-col gap-3 md:max-w-[440px]">
      <p role="status" className="text-[13px] text-muted">
        {message}
      </p>
      <Button size="form" onClick={() => refetch()} disabled={isFetching}>
        {t('health.recheck')}
      </Button>
    </div>
  )
}
