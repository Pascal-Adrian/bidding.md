import type { ReactNode } from 'react'
import { ChevronDown } from 'lucide-react'
import { Input } from '@bidding/ui/components/input'
import { cn } from '@bidding/ui/lib/utils'
import { REGIONS } from '@/config/regions'
import { parseWhole } from '@/features/search/utils/filters'
import { t } from '@/lib/i18n'

// The filter controls shared by the filter sheet (phone/tablet) and the desktop dropdowns.

export function Group({ title, children }: { title: string; children: ReactNode }) {
  return (
    <fieldset>
      <legend className="mb-2 text-[15px] font-bold">{title}</legend>
      {children}
    </fieldset>
  )
}

export function Chips({ children }: { children: ReactNode }) {
  return <div className="flex flex-wrap gap-2">{children}</div>
}

// Multi-select chip: selected = ink fill. 44 px tall (the screens draw 40; no touch target below 44).
export function Chip({ on, onClick, children }: { on: boolean; onClick: () => void; children: ReactNode }) {
  return (
    <button
      type="button"
      aria-pressed={on}
      onClick={onClick}
      className={cn(
        'h-11 cursor-pointer rounded-full border px-3.5 text-sm font-semibold outline-none focus-visible:ring-[3px] focus-visible:ring-accent/40',
        on ? 'border-ink bg-ink text-white' : 'border-line-strong bg-bg text-ink-2 hover:bg-surface',
      )}
    >
      {children}
    </button>
  )
}

type Bound = { label: string; value: number | undefined; onChange: (value: number | undefined) => void }

export function Range({ min, max }: { min: Bound; max: Bound }) {
  return (
    <div className="grid grid-cols-2 gap-2.5">
      {[
        { bound: min, placeholder: t('filters.from') },
        { bound: max, placeholder: t('filters.to') },
      ].map(({ bound, placeholder }) => (
        <Input
          key={bound.label}
          aria-label={bound.label}
          inputMode="numeric"
          placeholder={placeholder}
          value={bound.value ?? ''}
          onChange={(e) => bound.onChange(parseWhole(e.target.value))}
        />
      ))}
    </div>
  )
}

// RegionSelect picks one region (the API takes region slugs); the first option clears it.
// A native select: 35 options are too many for chips, and phones show their own picker.
export function RegionSelect({ value, onChange }: { value: string; onChange: (slug: string) => void }) {
  return (
    <div className="relative">
      <select
        aria-label={t('filters.regionLabel')}
        value={value}
        onChange={(e) => onChange(e.target.value)}
        className="h-12.5 w-full cursor-pointer appearance-none rounded-xl border border-line-strong bg-bg pr-10 pl-3.5 text-base outline-none focus-visible:border-accent focus-visible:ring-[3px] focus-visible:ring-accent/40"
      >
        <option value="">{t('filters.anyRegion')}</option>
        {REGIONS.map((r) => (
          <option key={r.slug} value={r.slug}>
            {r.name}
          </option>
        ))}
      </select>
      <ChevronDown className="pointer-events-none absolute top-1/2 right-3.5 size-4.5 -translate-y-1/2 text-muted" aria-hidden />
    </div>
  )
}
