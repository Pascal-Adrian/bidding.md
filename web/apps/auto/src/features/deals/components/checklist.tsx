import { Check } from 'lucide-react'
import { cn } from '@bidding/ui/lib/utils'
import { useSetStepMutation } from '@/features/deals/api/deals-api'
import type { Order } from '@/features/deals/types/deal'
import { stepKeys } from '@/features/deals/utils/steps'
import { t } from '@/lib/i18n'

const TOTAL = 5

// Checklist (docs/design.md §4 Checklist): "N of 5" with a bar, then the four steps the API
// stores, each a full-width toggle button (aria-pressed). The fifth is the confirmation.
export function Checklist({ order, disabled }: { order: Order; disabled: boolean }) {
  const [setStep] = useSetStepMutation()
  const steps = order.checklist.steps
  const done = steps.filter(Boolean).length + (order.checklist.confirmedAt ? 1 : 0)

  return (
    <div>
      <div className="flex items-center gap-3 pb-2">
        <span className="text-sm font-semibold text-ink-2">{t('complete.progress', { done, total: TOTAL })}</span>
        <span className="h-1.5 flex-1 overflow-hidden rounded-full bg-line" aria-hidden>
          <span className="block h-full rounded-full bg-accent" style={{ width: `${(done / TOTAL) * 100}%` }} />
        </span>
      </div>
      <ol className="divide-y divide-line">
        {steps.map((isDone, i) => {
          const n = i + 1
          const { title, help } = stepKeys(order.role, n)
          return (
            <li key={n}>
              <button
                type="button"
                aria-pressed={isDone}
                disabled={disabled}
                onClick={() => void setStep({ order, step: n, done: !isDone })}
                className="flex w-full cursor-pointer items-start gap-3 py-3.5 text-left disabled:cursor-default"
              >
                <span
                  className={cn(
                    'mt-0.5 flex size-6.5 flex-none items-center justify-center rounded-full border-2',
                    isDone ? 'border-accent bg-accent text-white' : 'border-[#C4C9D2]',
                  )}
                  aria-hidden
                >
                  {isDone && <Check className="size-4" strokeWidth={3} />}
                </span>
                <span>
                  <span className={cn('block font-semibold', isDone && 'text-muted line-through')}>
                    {n}. {t(title)}
                  </span>
                  <span className="block text-[13px] text-muted">{t(help)}</span>
                </span>
              </button>
            </li>
          )
        })}
      </ol>
    </div>
  )
}
