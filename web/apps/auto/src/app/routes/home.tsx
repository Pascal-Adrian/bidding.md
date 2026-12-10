import { useState } from 'react'
import { useSearchParams } from 'react-router'
import { Tabs, TabsContent, TabsList, TabsTrigger } from '@bidding/ui/components/tabs'
import { AppShell } from '@/components/layout/app-shell'
import { useHeaderParts } from '@/app/hooks/use-header-parts'
import { FilterDropdowns } from '@/features/search/components/filter-dropdowns'
import { FilterSheet } from '@/features/search/components/filter-sheet'
import { ListingGrid } from '@/features/search/components/listing-grid'
import type { SearchFilters } from '@/features/search/types/filters'
import { LIST_TABS, type ListTab } from '@/features/search/types/search'
import { readFilters, readQuery, readTab, writeFilters, writeTab } from '@/features/search/utils/search-params'
import { t, type MessageKey } from '@/lib/i18n'

const tabLabels: Record<ListTab, MessageKey> = {
  live: 'tabs.live',
  ending_today: 'tabs.endingToday',
  no_reserve: 'tabs.noReserve',
  upcoming: 'tabs.comingSoon',
  results: 'tabs.results',
}

// HomeRoute composes the auctions page (docs/design.md §5 Auctions): app shell, list tabs,
// filters (sheet on phone/tablet, dropdowns on desktop) and the listing grid. The tab and the
// filters live in the URL (?tab=results&make=BMW&fuel=diesel), so a link or reload keeps them.
export function HomeRoute() {
  const [searchParams, setSearchParams] = useSearchParams()
  const tab = readTab(searchParams)
  const filters = readFilters(searchParams)
  const q = readQuery(searchParams)
  const [filtersOpen, setFiltersOpen] = useState(false)
  const { account, hasUnread, loggedIn } = useHeaderParts()

  // A new filter set is a new history entry, so Back undoes it; switching tabs is not.
  const applyFilters = (next: SearchFilters) => setSearchParams(writeFilters(searchParams, next))

  return (
    <Tabs
      value={tab}
      onValueChange={(value) => setSearchParams(writeTab(searchParams, value as ListTab), { replace: true })}
      className="block"
    >
      <AppShell
        activeNav="auctions"
        account={account}
        hasUnread={hasUnread}
        onOpenFilters={() => setFiltersOpen(true)}
        filters={<FilterDropdowns filters={filters} onApply={applyFilters} />}
        tabs={
          <TabsList variant="line" aria-label={t('tabs.label')} className="md:gap-5.5 lg:gap-7">
            {LIST_TABS.map((value) => (
              <TabsTrigger key={value} value={value}>
                {t(tabLabels[value])}
              </TabsTrigger>
            ))}
          </TabsList>
        }
      >
        <h1 className="sr-only">{t('home.title')}</h1>
        <TabsContent value={tab}>
          <ListingGrid tab={tab} filters={filters} q={q} canWatch={loggedIn} />
        </TabsContent>
      </AppShell>

      <FilterSheet open={filtersOpen} onOpenChange={setFiltersOpen} filters={filters} onApply={applyFilters} />
    </Tabs>
  )
}
