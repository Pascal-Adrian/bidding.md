import { Button } from '@bidding/ui/components/button'
import { useGetHealthQuery } from '@/features/health/api/get-health'
import { t } from '@/lib/i18n'

// HealthStatus shows whether the backend and its database answer GET /api/health.
export function HealthStatus() {
  const { data, isFetching, isError, refetch } = useGetHealthQuery()

  let message = t('health.checking')
  if (!isFetching) {
    if (data?.status === 'ok') message = t('health.ok')
    else if (isError) message = t('health.down')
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
