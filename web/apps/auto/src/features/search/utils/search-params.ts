import {
  DRIVETRAINS,
  FUELS,
  GEARBOXES,
  type Drivetrain,
  type Fuel,
  type Gearbox,
  type SearchFilters,
} from '@/features/search/types/filters'
import { LIST_TABS, type ListTab } from '@/features/search/types/search'
import { emptyFilters } from '@/features/search/utils/filters'

// The filters live in the page URL, so a link or a reload shows the same list. The URL uses the
// API's parameter names, with prices in whole euros (?priceMax=20000) because people read it;
// toApiParams converts them to cents. Lists repeat the parameter: ?fuel=diesel&fuel=lpg.

const NUMBER_KEYS = ['priceMin', 'priceMax', 'yearMin', 'yearMax', 'mileageMax'] as const
const FILTER_KEYS = [...NUMBER_KEYS, 'make', 'fuel', 'gearbox', 'drivetrain', 'region', 'noReserve']

// readTab returns ?tab=, or "live" (the default tab) when it is missing or unknown.
export function readTab(params: URLSearchParams): ListTab {
  const tab = params.get('tab')
  return LIST_TABS.find((x) => x === tab) ?? 'live'
}

// oneOf keeps the values of a list parameter that are allowed, so a hand-edited URL can't
// put an unknown value into the filters.
function oneOf<T extends string>(values: string[], allowed: readonly T[]): T[] {
  return allowed.filter((a) => values.includes(a))
}

// The header's search box: ?q= (at most 80 characters, as the API accepts).
export const MAX_QUERY_LENGTH = 80

// readQuery returns the search box text from the URL, trimmed; "" when there is none.
export function readQuery(params: URLSearchParams): string {
  return (params.get('q') ?? '').trim().slice(0, MAX_QUERY_LENGTH)
}

// readFilters parses the filters from the page URL; anything malformed is left out.
export function readFilters(params: URLSearchParams): SearchFilters {
  const filters: SearchFilters = {
    ...emptyFilters,
    fuel: oneOf<Fuel>(params.getAll('fuel'), FUELS),
    gearbox: oneOf<Gearbox>(params.getAll('gearbox'), GEARBOXES),
    drivetrain: oneOf<Drivetrain>(params.getAll('drivetrain'), DRIVETRAINS),
    region: params.get('region') ?? '',
    noReserve: params.get('noReserve') === 'true',
  }
  const make = params.get('make')?.trim()
  if (make) {
    filters.make = make
  }
  for (const key of NUMBER_KEYS) {
    const text = params.get(key)
    if (text !== null && /^\d+$/.test(text)) {
      filters[key] = Number(text)
    }
  }
  return filters
}

// writeFilters returns a copy of params with the filters replaced; other parameters
// (tab, the header's q) are kept. Empty filters are left out, so the URL stays short.
export function writeFilters(params: URLSearchParams, filters: SearchFilters): URLSearchParams {
  const next = new URLSearchParams(params)
  for (const key of FILTER_KEYS) {
    next.delete(key)
  }
  if (filters.make) {
    next.set('make', filters.make)
  }
  for (const key of NUMBER_KEYS) {
    const value = filters[key]
    if (value !== undefined) {
      next.set(key, String(value))
    }
  }
  for (const value of filters.fuel) next.append('fuel', value)
  for (const value of filters.gearbox) next.append('gearbox', value)
  for (const value of filters.drivetrain) next.append('drivetrain', value)
  if (filters.region) {
    next.set('region', filters.region)
  }
  if (filters.noReserve) {
    next.set('noReserve', 'true')
  }
  return next
}

// writeTab returns a copy of params on another tab; "live" is the default, so it is left out.
export function writeTab(params: URLSearchParams, tab: ListTab): URLSearchParams {
  const next = new URLSearchParams(params)
  if (tab === 'live') {
    next.delete('tab')
  } else {
    next.set('tab', tab)
  }
  return next
}

// toApiParams builds the GET /api/search query string of one page. The "No reserve" tab is the
// noReserve filter on every status (left out = every approved listing); the other tabs are the
// API's status values. Euros become cents; empty lists are left out (an empty value would
// match nothing).
export function toApiParams(
  filters: SearchFilters,
  tab: ListTab,
  page: number,
  pageSize: number,
  q = '',
): URLSearchParams {
  const api = new URLSearchParams()
  if (q) api.set('q', q)
  if (tab !== 'no_reserve') {
    api.set('status', tab)
  }
  if (filters.make) api.set('make', filters.make)
  if (filters.priceMin !== undefined) api.set('priceMin', String(filters.priceMin * 100))
  if (filters.priceMax !== undefined) api.set('priceMax', String(filters.priceMax * 100))
  if (filters.yearMin !== undefined) api.set('yearMin', String(filters.yearMin))
  if (filters.yearMax !== undefined) api.set('yearMax', String(filters.yearMax))
  if (filters.mileageMax !== undefined) api.set('mileageMax', String(filters.mileageMax))
  for (const value of filters.fuel) api.append('fuel', value)
  for (const value of filters.gearbox) api.append('gearbox', value)
  for (const value of filters.drivetrain) api.append('drivetrain', value)
  if (filters.region) api.set('region', filters.region)
  if (filters.noReserve || tab === 'no_reserve') api.set('noReserve', 'true')
  api.set('page', String(page))
  api.set('pageSize', String(pageSize))
  return api
}
