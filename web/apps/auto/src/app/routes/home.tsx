import { HealthStatus } from '@/features/health/components/health-status'
import { t } from '@/lib/i18n'

export function HomeRoute() {
  return (
    <main className="mx-auto max-w-[1280px] px-4 py-8 md:px-6 lg:px-8">
      <p className="text-[22px] font-extrabold tracking-[-0.04em]">
        auto.bidding<span className="text-accent">.md</span>
      </p>
      <h1 className="mt-6 text-2xl font-bold md:text-[28px] lg:text-[34px]">{t('home.title')}</h1>
      <p className="mt-2 text-[15px] text-ink-2">{t('home.subtitle')}</p>
      <HealthStatus />
    </main>
  )
}
