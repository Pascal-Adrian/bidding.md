import { useState, type ReactNode } from 'react'
import { ChevronDown } from 'lucide-react'
import { Button } from '@bidding/ui/components/button'
import { Popover, PopoverContent, PopoverTrigger } from '@bidding/ui/components/popover'
import { cn } from '@bidding/ui/lib/utils'
import { Chip, Chips, Range, RegionSelect } from '@/features/search/components/filter-fields'
import { FUELS, GEARBOXES, POPULAR_MAKES, type SearchFilters } from '@/features/search/types/filters'
import { toggle } from '@/features/search/utils/filters'
import { t } from '@/lib/i18n'

type FilterDropdownsProps = {
  filters: SearchFilters
  onApply: (filters: SearchFilters) => void
}

type Set = <K extends keyof SearchFilters>(key: K, value: SearchFilters[K]) => void

// FilterDropdowns are the desktop filters on the right of the tabs (docs/design.md §4 Tabs):
// Make, Price, Year, Fuel, Gearbox, Region. Each opens a popover with the same controls as the
// filter sheet; as there, changes are a draft until "Apply". Hidden below lg (the sheet is used).
export function FilterDropdowns({ filters, onApply }: FilterDropdownsProps) {
  return (
    <div className="hidden gap-2 lg:flex">
      <Dropdown
        label={t('filters.make')}
        active={filters.make !== undefined}
        filters={filters}
        onApply={onApply}
        render={(draft, set) => (
          <Chips>
            {POPULAR_MAKES.map((make) => (
              <Chip key={make} on={draft.make === make} onClick={() => set('make', draft.make === make ? undefined : make)}>
                {make}
              </Chip>
            ))}
          </Chips>
        )}
      />
      <Dropdown
        label={t('filters.priceShort')}
        active={filters.priceMin !== undefined || filters.priceMax !== undefined}
        filters={filters}
        onApply={onApply}
        render={(draft, set) => (
          <Range
            min={{ label: t('filters.priceMin'), value: draft.priceMin, onChange: (v) => set('priceMin', v) }}
            max={{ label: t('filters.priceMax'), value: draft.priceMax, onChange: (v) => set('priceMax', v) }}
          />
        )}
      />
      <Dropdown
        label={t('filters.year')}
        active={filters.yearMin !== undefined || filters.yearMax !== undefined}
        filters={filters}
        onApply={onApply}
        render={(draft, set) => (
          <Range
            min={{ label: t('filters.yearMin'), value: draft.yearMin, onChange: (v) => set('yearMin', v) }}
            max={{ label: t('filters.yearMax'), value: draft.yearMax, onChange: (v) => set('yearMax', v) }}
          />
        )}
      />
      <Dropdown
        label={t('filters.fuel')}
        active={filters.fuel.length > 0}
        filters={filters}
        onApply={onApply}
        render={(draft, set) => (
          <Chips>
            {FUELS.map((fuel) => (
              <Chip key={fuel} on={draft.fuel.includes(fuel)} onClick={() => set('fuel', toggle(draft.fuel, fuel))}>
                {t(`vehicle.fuel.${fuel}`)}
              </Chip>
            ))}
          </Chips>
        )}
      />
      <Dropdown
        label={t('filters.gearbox')}
        active={filters.gearbox.length > 0}
        filters={filters}
        onApply={onApply}
        render={(draft, set) => (
          <Chips>
            {GEARBOXES.map((gearbox) => (
              <Chip
                key={gearbox}
                on={draft.gearbox.includes(gearbox)}
                onClick={() => set('gearbox', toggle(draft.gearbox, gearbox))}
              >
                {t(`vehicle.gearbox.${gearbox}`)}
              </Chip>
            ))}
          </Chips>
        )}
      />
      <Dropdown
        label={t('filters.regionShort')}
        active={filters.region !== ''}
        filters={filters}
        onApply={onApply}
        align="end"
        render={(draft, set) => <RegionSelect value={draft.region} onChange={(region) => set('region', region)} />}
      />
    </div>
  )
}

type DropdownProps = FilterDropdownsProps & {
  label: string
  // A filter of this dropdown is set: the trigger gets an ink border and bold text.
  active: boolean
  align?: 'start' | 'end'
  render: (draft: SearchFilters, set: Set) => ReactNode
}

// Dropdown: a 36 px trigger (the screens' size; it sits in the 44 px tab row, desktop only)
// and a popover holding the controls.
function Dropdown({ label, active, align = 'start', filters, onApply, render }: DropdownProps) {
  const [open, setOpen] = useState(false)
  return (
    <Popover open={open} onOpenChange={setOpen}>
      <PopoverTrigger
        className={cn(
          'flex h-9 cursor-pointer items-center gap-1.5 rounded-[10px] border bg-bg px-3 text-sm outline-none hover:bg-surface focus-visible:ring-[3px] focus-visible:ring-accent/40',
          active ? 'border-ink font-semibold text-ink' : 'border-line text-ink-2',
        )}
      >
        {label}
        <ChevronDown className="size-3.5 text-muted" strokeWidth={2} aria-hidden />
      </PopoverTrigger>
      <PopoverContent align={align} aria-label={label} className="w-80">
        {/* Radix unmounts the content when closed, so the draft starts from `filters` on every open. */}
        <DropdownForm
          initial={filters}
          render={render}
          onApply={(next) => {
            onApply(next)
            setOpen(false)
          }}
        />
      </PopoverContent>
    </Popover>
  )
}

function DropdownForm({
  initial,
  render,
  onApply,
}: {
  initial: SearchFilters
  render: DropdownProps['render']
  onApply: (filters: SearchFilters) => void
}) {
  const [draft, setDraft] = useState(initial)
  const set: Set = (key, value) => setDraft({ ...draft, [key]: value })

  return (
    <form
      className="flex flex-col gap-4"
      onSubmit={(event) => {
        event.preventDefault()
        onApply(draft)
      }}
    >
      {render(draft, set)}
      <Button type="submit" className="font-bold">
        {t('filters.apply')}
      </Button>
    </form>
  )
}
