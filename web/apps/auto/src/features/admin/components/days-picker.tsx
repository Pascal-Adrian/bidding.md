import { cn } from '@bidding/ui/lib/utils'
import { SUSPEND_DAYS } from '@/features/admin/utils/actions'
import { t } from '@/lib/i18n'

// DaysPicker: 1, 7 or 30 days, as chips (a radio group).
export function DaysPicker({ days, onChange }: { days: number; onChange: (days: number) => void }) {
  return (
    <fieldset>
      <legend className="mb-1.5 text-sm font-semibold">{t('admin.action.duration')}</legend>
      <div className="flex gap-2">
        {SUSPEND_DAYS.map((d) => (
          <label
            key={d}
            className={cn(
              'flex h-11 cursor-pointer items-center rounded-full border px-4 text-sm font-semibold has-focus-visible:ring-[3px] has-focus-visible:ring-accent/40',
              d === days ? 'border-ink bg-ink text-white' : 'border-line-strong bg-bg text-ink-2',
            )}
          >
            <input type="radio" name="suspend-days" value={d} checked={d === days} onChange={() => onChange(d)} className="sr-only" />
            {t('admin.action.days', { count: d })}
          </label>
        ))}
      </div>
    </fieldset>
  )
}
