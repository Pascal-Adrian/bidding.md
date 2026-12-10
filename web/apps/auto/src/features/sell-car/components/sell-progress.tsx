import { cn } from '@bidding/ui/lib/utils'
import { STEPS } from '@/features/sell-car/utils/steps'
import { t } from '@/lib/i18n'

// SellProgress is the 4-segment bar with "1. Car" … under each segment.
export function SellProgress({ step }: { step: number }) {
  return (
    <ol className="flex gap-1.5" aria-label={t('sell.progress', { step: step + 1, total: STEPS.length })}>
      {STEPS.map((key, i) => (
        <li key={key} className="min-w-0 flex-1" aria-current={i === step ? 'step' : undefined}>
          <div className={cn('h-1 rounded-full', i <= step ? 'bg-accent' : 'bg-line')} />
          <div className={cn('mt-1.5 truncate text-xs', i === step ? 'font-bold text-ink' : i < step ? 'text-ink-2' : 'text-muted')}>
            {i + 1}. {t(key)}
          </div>
        </li>
      ))}
    </ol>
  )
}
