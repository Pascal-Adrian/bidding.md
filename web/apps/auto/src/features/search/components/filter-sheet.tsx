import { useState } from 'react'
import { Button } from '@bidding/ui/components/button'
import { Input } from '@bidding/ui/components/input'
import { Sheet, SheetContent, SheetDescription, SheetFooter, SheetHeader, SheetTitle } from '@bidding/ui/components/sheet'
import { Switch } from '@bidding/ui/components/switch'
import { Chip, Chips, Group, Range, RegionSelect } from '@/features/search/components/filter-fields'
import { DRIVETRAINS, FUELS, GEARBOXES, POPULAR_MAKES, type SearchFilters } from '@/features/search/types/filters'
import { countFilters, emptyFilters, parseWhole, toggle } from '@/features/search/utils/filters'
import { t } from '@/lib/i18n'

type FilterSheetProps = {
  open: boolean
  onOpenChange: (open: boolean) => void
  filters: SearchFilters
  onApply: (filters: SearchFilters) => void
}

// FilterSheet (docs/design.md §4 Filters): a bottom sheet over the list on phone, 520 px wide
// and centred on tablet. Desktop keeps inline dropdowns and never opens it.
// Changes are a draft until "Show results"; closing the sheet any other way drops them.
export function FilterSheet({ open, onOpenChange, filters, onApply }: FilterSheetProps) {
  return (
    <Sheet open={open} onOpenChange={onOpenChange}>
      <SheetContent className="md:inset-x-auto md:left-1/2 md:max-h-[80dvh] md:w-130 md:-translate-x-1/2">
        {/* Radix unmounts the content when closed, so the draft starts from `filters` on every open. */}
        <FilterForm
          initial={filters}
          onApply={(next) => {
            onApply(next)
            onOpenChange(false)
          }}
        />
      </SheetContent>
    </Sheet>
  )
}

function FilterForm({ initial, onApply }: { initial: SearchFilters; onApply: (f: SearchFilters) => void }) {
  const [draft, setDraft] = useState(initial)
  const count = countFilters(draft)

  const set = <K extends keyof SearchFilters>(key: K, value: SearchFilters[K]) => setDraft({ ...draft, [key]: value })

  return (
    <form
      className="flex min-h-0 flex-1 flex-col"
      onSubmit={(event) => {
        event.preventDefault()
        onApply(draft)
      }}
    >
      <SheetHeader className="flex-none gap-0 border-b border-line px-4 pt-2.5 pb-3">
        <span className="mx-auto mb-2.5 h-1 w-10 rounded-full bg-line-strong" aria-hidden />
        <div className="flex items-center justify-between">
          <SheetTitle>{t('filters.title')}</SheetTitle>
          <Button type="button" variant="ghost" className="-mr-3 px-3 text-accent" onClick={() => setDraft(emptyFilters)}>
            {t('filters.reset')}
          </Button>
        </div>
        {/* Radix wants a description; the visible title already says it all. */}
        <SheetDescription className="sr-only">{t('filters.showResults')}</SheetDescription>
      </SheetHeader>

      <div className="flex flex-1 flex-col gap-5.5 overflow-y-auto p-4">
        <Group title={t('filters.make')}>
          <Chips>
            {POPULAR_MAKES.map((make) => (
              <Chip key={make} on={draft.make === make} onClick={() => set('make', draft.make === make ? undefined : make)}>
                {make}
              </Chip>
            ))}
          </Chips>
        </Group>

        <Group title={t('filters.price')}>
          <Range
            min={{ label: t('filters.priceMin'), value: draft.priceMin, onChange: (v) => set('priceMin', v) }}
            max={{ label: t('filters.priceMax'), value: draft.priceMax, onChange: (v) => set('priceMax', v) }}
          />
        </Group>

        <Group title={t('filters.year')}>
          <Range
            min={{ label: t('filters.yearMin'), value: draft.yearMin, onChange: (v) => set('yearMin', v) }}
            max={{ label: t('filters.yearMax'), value: draft.yearMax, onChange: (v) => set('yearMax', v) }}
          />
        </Group>

        <Group title={t('filters.mileage')}>
          <Input
            aria-label={t('filters.mileage')}
            inputMode="numeric"
            placeholder={t('filters.mileagePlaceholder')}
            value={draft.mileageMax ?? ''}
            onChange={(e) => set('mileageMax', parseWhole(e.target.value))}
          />
        </Group>

        <Group title={t('filters.fuel')}>
          <Chips>
            {FUELS.map((fuel) => (
              <Chip key={fuel} on={draft.fuel.includes(fuel)} onClick={() => set('fuel', toggle(draft.fuel, fuel))}>
                {t(`vehicle.fuel.${fuel}`)}
              </Chip>
            ))}
          </Chips>
        </Group>

        <Group title={t('filters.gearbox')}>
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
        </Group>

        <Group title={t('filters.drivetrain')}>
          <Chips>
            {DRIVETRAINS.map((drive) => (
              <Chip
                key={drive}
                on={draft.drivetrain.includes(drive)}
                onClick={() => set('drivetrain', toggle(draft.drivetrain, drive))}
              >
                {t(`vehicle.drivetrain.${drive}`)}
              </Chip>
            ))}
          </Chips>
        </Group>

        <Group title={t('filters.region')}>
          <RegionSelect value={draft.region} onChange={(region) => set('region', region)} />
        </Group>

        <div className="flex items-center justify-between gap-3">
          <span>
            <span id="filter-no-reserve" className="block font-bold">
              {t('filters.noReserve')}
            </span>
            <span className="block text-[13px] text-muted">{t('filters.noReserveHint')}</span>
          </span>
          <Switch
            aria-labelledby="filter-no-reserve"
            checked={draft.noReserve}
            onCheckedChange={(checked) => set('noReserve', checked)}
          />
        </div>
      </div>

      <SheetFooter className="mt-0 flex-none border-t border-line px-4 pt-3 pb-[calc(1.125rem+env(safe-area-inset-bottom))]">
        <Button type="submit" size="form" className="font-bold">
          {count > 0 ? t('filters.showResultsCount', { count }) : t('filters.showResults')}
        </Button>
      </SheetFooter>
    </form>
  )
}
