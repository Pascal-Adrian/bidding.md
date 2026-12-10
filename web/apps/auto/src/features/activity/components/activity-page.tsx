import { useState } from 'react'
import { Link, useNavigate } from 'react-router'
import { Button } from '@bidding/ui/components/button'
import { Skeleton } from '@bidding/ui/components/skeleton'
import { Tabs, TabsContent, TabsList, TabsTrigger } from '@bidding/ui/components/tabs'
import { ListingCard, ListingCardSkeleton } from '@/components/listing-card'
import {
  useGetMyBidsQuery,
  useGetMyCarsQuery,
  useGetWatchlistInfiniteQuery,
  useRelistCarMutation,
} from '@/features/activity/api/activity-api'
import { ActivityRow } from '@/features/activity/components/activity-row'
import { ACTIVITY_TABS, type ActivityTab } from '@/features/activity/types/activity'
import { bidRow, carRow, type RowView } from '@/features/activity/utils/rows'
import { useNow } from '@/hooks/use-now'
import { useWatchToggle } from '@/hooks/use-watch-toggle'
import { t, type MessageKey } from '@/lib/i18n'
import { useGetRatesQuery } from '@/lib/rates-api'

const tabLabels: Record<ActivityTab, MessageKey> = {
  bids: 'activity.tab.bids',
  cars: 'activity.tab.cars',
  watching: 'activity.tab.watching',
}

type ActivityPageProps = {
  tab: ActivityTab
  onTabChange: (tab: ActivityTab) => void
}

// ActivityPage (docs/design.md §4 My activity): title + "Sell a car", tabs with counts
// (My bids · My cars · Watching), then rows (bids, cars) or listing cards (watching). The tab
// lives in the URL (?tab=), kept by the route.
export function ActivityPage({ tab, onTabChange }: ActivityPageProps) {
  const bids = useGetMyBidsQuery()
  const cars = useGetMyCarsQuery()
  const watching = useGetWatchlistInfiniteQuery()
  const counts: Record<ActivityTab, number | undefined> = {
    bids: bids.data?.length,
    cars: cars.data?.length,
    watching: watching.data?.pages[0]?.total,
  }

  return (
    <div className="mx-auto max-w-260">
      <div className="flex items-center justify-between gap-4">
        <h1 className="text-[26px] font-extrabold tracking-tight md:text-[30px]">{t('activity.title')}</h1>
        <Button asChild variant="outline">
          <Link to="/sell">{t('activity.sellCar')}</Link>
        </Button>
      </div>

      <Tabs value={tab} onValueChange={(v) => onTabChange(v as ActivityTab)} className="mt-3 block">
        <TabsList variant="line" aria-label={t('activity.title')} className="gap-6 border-b border-line">
          {ACTIVITY_TABS.map((value) => (
            <TabsTrigger key={value} value={value}>
              {t(tabLabels[value])}
              {counts[value] !== undefined && <span className="ml-1.5 text-muted tabular-nums">{counts[value]}</span>}
            </TabsTrigger>
          ))}
        </TabsList>
        <TabsContent value="bids">
          <BidRows query={bids} />
        </TabsContent>
        <TabsContent value="cars">
          <CarRows query={cars} />
        </TabsContent>
        <TabsContent value="watching">
          <WatchingGrid />
        </TabsContent>
      </Tabs>
    </div>
  )
}

type ListState<T> = { data?: T[]; isLoading: boolean; isError: boolean; refetch: () => unknown }

function BidRows({ query }: { query: ListState<Parameters<typeof bidRow>[0]> }) {
  const now = useNow()
  return <Rows state={query} rows={query.data?.map((b) => bidRow(b, now))} empty="activity.empty.bids" />
}

function CarRows({ query }: { query: ListState<Parameters<typeof carRow>[0]> }) {
  const now = useNow()
  const navigate = useNavigate()
  const [relist, { isLoading }] = useRelistCarMutation()
  const [error, setError] = useState(false)

  // Relist makes a new draft (a Prototype clone) and opens it in the sell form.
  const onRelist = async (listingId: string) => {
    setError(false)
    try {
      const draft = await relist(listingId).unwrap()
      void navigate(`/sell/${draft.id}`)
    } catch {
      setError(true)
    }
  }

  return (
    <>
      {error && (
        <p role="alert" className="pt-4 text-sm font-semibold text-error">
          {t('activity.relistFailed')}
        </p>
      )}
      <Rows
        state={query}
        rows={query.data?.map((c) => carRow(c, now))}
        empty="activity.empty.cars"
        onRelist={(id) => void onRelist(id)}
        relisting={isLoading}
      />
    </>
  )
}

type RowsProps = {
  state: ListState<unknown>
  rows?: RowView[]
  empty: MessageKey
  onRelist?: (listingId: string) => void
  relisting?: boolean
}

function Rows({ state, rows, empty, onRelist, relisting }: RowsProps) {
  if (state.isLoading) {
    return (
      <ul aria-hidden className="divide-y divide-line">
        {[0, 1, 2].map((i) => (
          <li key={i} className="flex gap-3.5 py-4">
            <Skeleton className="h-14.25 w-19 rounded-[10px] md:h-18 md:w-24" />
            <div className="flex-1 space-y-2">
              <Skeleton className="h-5 w-24" />
              <Skeleton className="h-4 w-3/5" />
            </div>
          </li>
        ))}
      </ul>
    )
  }
  if (state.isError || !rows) {
    return <LoadError retry={state.refetch} />
  }
  if (rows.length === 0) {
    return <p className="py-8 text-muted">{t(empty)}</p>
  }
  return (
    <ul className="divide-y divide-line">
      {rows.map((row) => (
        <li key={row.key}>
          <ActivityRow row={row} onRelist={onRelist} relisting={relisting} />
        </li>
      ))}
    </ul>
  )
}

function LoadError({ retry }: { retry: () => unknown }) {
  return (
    <div role="alert" className="flex flex-col items-start gap-3 py-8">
      <p className="text-ink-2">{t('activity.error')}</p>
      <Button variant="outline" onClick={() => void retry()}>
        {t('list.retry')}
      </Button>
    </div>
  )
}

// The same cache entry as the tab count above: RTK Query sends one request for both.
function WatchingGrid() {
  const query = useGetWatchlistInfiniteQuery()
  const now = useNow()
  const { data: rates } = useGetRatesQuery()
  const watch = useWatchToggle()
  const grid = 'grid grid-cols-1 gap-y-5.5 pt-5 md:grid-cols-2 md:gap-x-5 md:gap-y-7 lg:grid-cols-4 lg:gap-x-6'

  if (query.isLoading) {
    return (
      <div className={grid} aria-hidden>
        {[0, 1, 2, 3].map((i) => (
          <ListingCardSkeleton key={i} />
        ))}
      </div>
    )
  }
  if (query.isError || !query.data) {
    return <LoadError retry={query.refetch} />
  }
  const cards = query.data.pages.flatMap((p) => p.items)
  if (cards.length === 0) {
    return <p className="py-8 text-muted">{t('activity.empty.watching')}</p>
  }
  return (
    <>
      <ul className={grid}>
        {cards.map((card) => (
          <li key={card.id}>
            <ListingCard
              card={card}
              now={now}
              rates={rates}
              watched={watch.isWatched(card.id, card.watched)}
              onToggleWatch={() => void watch.toggle(card.id, card.watched)}
            />
          </li>
        ))}
      </ul>
      {query.hasNextPage && (
        <div className="mt-8 flex justify-center">
          <Button variant="outline" disabled={query.isFetchingNextPage} onClick={() => void query.fetchNextPage()}>
            {t('common.showMore')}
          </Button>
        </div>
      )}
    </>
  )
}
