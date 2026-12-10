import { useState } from 'react'
import { useSearchParams } from 'react-router'
import { Tabs, TabsContent, TabsList, TabsTrigger } from '@bidding/ui/components/tabs'
import { AppShell } from '@/components/layout/app-shell'
import { AccountLink } from '@/features/auth/components/account-link'
import { HealthStatus } from '@/features/health/components/health-status'
import { FilterSheet } from '@/features/search/components/filter-sheet'
import type { SearchFilters } from '@/features/search/types/filters'
import { emptyFilters } from '@/features/search/utils/filters'
import { t, type MessageKey } from '@/lib/i18n'

// The list tabs, named after GET /api/search's status values; "No reserve" is the
// noReserve filter as a shortcut.
const listTabs: { value: string; label: MessageKey }[] = [
  { value: 'live', label: 'tabs.live' },
  { value: 'ending_today', label: 'tabs.endingToday' },
  { value: 'no_reserve', label: 'tabs.noReserve' },
  { value: 'upcoming', label: 'tabs.comingSoon' },
  { value: 'results', label: 'tabs.results' },
]

// HomeRoute composes the auctions page: app shell, list tabs (kept in ?tab= so a link or
// reload keeps the tab) and the filter sheet. The listing grid comes with search.
export function HomeRoute() {
  const [searchParams, setSearchParams] = useSearchParams()
  const tab = listTabs.some((x) => x.value === searchParams.get('tab')) ? searchParams.get('tab')! : 'live'
  const [filtersOpen, setFiltersOpen] = useState(false)
  const [filters, setFilters] = useState<SearchFilters>(emptyFilters)

  return (
    <Tabs
      value={tab}
      onValueChange={(value) => setSearchParams(value === 'live' ? {} : { tab: value }, { replace: true })}
      className="block"
    >
      <AppShell
        activeNav="auctions"
        account={<AccountLink />}
        onOpenFilters={() => setFiltersOpen(true)}
        tabs={
          <TabsList variant="line" aria-label={t('tabs.label')} className="md:gap-5.5 lg:gap-7">
            {listTabs.map((x) => (
              <TabsTrigger key={x.value} value={x.value}>
                {t(x.label)}
              </TabsTrigger>
            ))}
          </TabsList>
        }
      >
        <TabsContent value={tab}>
          <h1 className="text-2xl font-bold md:text-[28px] lg:text-[34px]">{t('home.title')}</h1>
          <p className="mt-2 text-[15px] text-ink-2">{t('home.subtitle')}</p>
          <HealthStatus />
        </TabsContent>
      </AppShell>

      <FilterSheet open={filtersOpen} onOpenChange={setFiltersOpen} filters={filters} onApply={setFilters} />
    </Tabs>
  )
}
