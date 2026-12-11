import { Button } from '@bidding/ui/components/button'
import { useSearchListingsInfiniteQuery, PAGE_SIZE, type SearchArg } from '@/features/search/api/search-api'
import { ListingCard, ListingCardSkeleton } from '@/components/listing-card'
import { useNow } from '@/hooks/use-now'
import { useWatchToggle } from '@/hooks/use-watch-toggle'
import { t } from '@/lib/i18n'
import { useGetRatesQuery } from '@/lib/rates-api'

// Grid of docs/design.md §5: 1 column on phone, 2 on tablet, 4 on desktop.
const grid = 'grid grid-cols-1 gap-y-5.5 md:grid-cols-2 md:gap-x-5 md:gap-y-7 lg:grid-cols-4 lg:gap-x-6 lg:gap-y-8'

type ListingGridProps = SearchArg & {
  // A logged-in visitor gets the watch hearts (the route knows; this feature doesn't import auth).
  canWatch?: boolean
}

// ListingGrid shows the search results of one tab + filters: skeleton cards while the first page
// loads, then the cards and a "Show more" button until every match is shown.
export function ListingGrid({ canWatch = false, ...arg }: ListingGridProps) {
  const { data, isLoading, isError, isFetchingNextPage, hasNextPage, fetchNextPage, refetch } =
    useSearchListingsInfiniteQuery(arg)
  const watch = useWatchToggle()
  // The rates only add the lei amount; the cards show without them.
  const { data: rates } = useGetRatesQuery()
  const now = useNow()

  if (isLoading) {
    return (
      <div className={grid} role="status" aria-label={t('list.loading')}>
        {Array.from({ length: 8 }, (_, i) => (
          <ListingCardSkeleton key={i} />
        ))}
      </div>
    )
  }

  if (isError || !data) {
    return (
      <div role="alert" className="flex flex-col items-start gap-3 py-8">
        <p className="text-ink-2">{t('list.error')}</p>
        <Button variant="outline" onClick={() => void refetch()}>
          {t('list.retry')}
        </Button>
      </div>
    )
  }

  const cards = data.pages.flatMap((page) => page.items)
  const total = data.pages.at(-1)?.total ?? 0

  if (cards.length === 0) {
    return <p className="py-8 text-ink-2">{t('list.empty')}</p>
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
              onToggleWatch={canWatch ? () => void watch.toggle(card.id, card.watched) : undefined}
            />
          </li>
        ))}
        {isFetchingNextPage &&
          Array.from({ length: Math.min(PAGE_SIZE, total - cards.length, 4) }, (_, i) => (
            <li key={`skeleton-${i}`}>
              <ListingCardSkeleton />
            </li>
          ))}
      </ul>
      {hasNextPage && (
        <div className="mt-8 flex justify-center">
          <Button variant="outline" disabled={isFetchingNextPage} onClick={() => void fetchNextPage()}>
            {t('list.showMore', { shown: cards.length, total })}
          </Button>
        </div>
      )}
    </>
  )
}
