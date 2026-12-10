import { baseApi } from '@bidding/api/base-api'
import type { SearchFilters } from '@/features/search/types/filters'
import type { ListTab, SearchPage } from '@/features/search/types/search'
import { toApiParams } from '@/features/search/utils/search-params'

export const PAGE_SIZE = 24

// q is the header's search box text ("" = none); kept apart from the filters, which the
// filter sheet clears.
export type SearchArg = { filters: SearchFilters; tab: ListTab; q?: string }

// searchListings is an RTK Query infinite query: one cache entry per tab + filters, holding
// every page loaded so far. fetchNextPage asks for the next page until all `total` are shown.
const searchApi = baseApi.injectEndpoints({
  endpoints: (build) => ({
    searchListings: build.infiniteQuery<SearchPage, SearchArg, number>({
      infiniteQueryOptions: {
        initialPageParam: 1,
        getNextPageParam: (lastPage, _allPages, lastPageParam) =>
          lastPage.page * lastPage.pageSize < lastPage.total ? lastPageParam + 1 : undefined,
      },
      query: ({ queryArg, pageParam }) =>
        `/search?${toApiParams(queryArg.filters, queryArg.tab, pageParam, PAGE_SIZE, queryArg.q).toString()}`,
    }),
  }),
})

export const { useSearchListingsInfiniteQuery } = searchApi
