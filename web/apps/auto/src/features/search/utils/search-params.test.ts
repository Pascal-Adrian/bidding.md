import { describe, expect, it } from 'vitest'
import { emptyFilters } from '@/features/search/utils/filters'
import { readFilters, readQuery, readTab, toApiParams, writeFilters, writeTab } from '@/features/search/utils/search-params'

describe('readTab', () => {
  it.each([
    { url: '', want: 'live' },
    { url: 'tab=results', want: 'results' },
    { url: 'tab=nonsense', want: 'live' },
  ])('"$url" → $want', ({ url, want }) => {
    expect(readTab(new URLSearchParams(url))).toBe(want)
  })
})

describe('readFilters / writeFilters', () => {
  const filters = {
    ...emptyFilters,
    make: 'BMW',
    priceMax: 20000,
    yearMin: 2015,
    fuel: ['diesel' as const, 'hybrid' as const],
    region: 'chisinau',
    noReserve: true,
  }

  it('round-trips through the URL and keeps other parameters', () => {
    const params = writeFilters(new URLSearchParams('tab=results&q=passat'), filters)
    expect(params.toString()).toBe(
      'tab=results&q=passat&make=BMW&priceMax=20000&yearMin=2015&fuel=diesel&fuel=hybrid&region=chisinau&noReserve=true',
    )
    expect(readFilters(params)).toEqual(filters)
  })

  it('removes cleared filters', () => {
    const params = writeFilters(new URLSearchParams('make=BMW&fuel=lpg&tab=upcoming'), emptyFilters)
    expect(params.toString()).toBe('tab=upcoming')
  })

  it('drops malformed values from a hand-edited URL', () => {
    const got = readFilters(new URLSearchParams('priceMax=lots&yearMin=-1&fuel=coal&fuel=lpg&gearbox=cvt&noReserve=yes'))
    expect(got).toEqual({ ...emptyFilters, fuel: ['lpg'] })
  })
})

describe('writeTab', () => {
  it('leaves the default tab out of the URL and keeps the filters', () => {
    expect(writeTab(new URLSearchParams('tab=results&make=BMW'), 'live').toString()).toBe('make=BMW')
    expect(writeTab(new URLSearchParams('make=BMW'), 'upcoming').toString()).toBe('make=BMW&tab=upcoming')
  })
})

describe('readQuery', () => {
  it.each([
    { url: '', want: '' },
    { url: 'q=+Passat+B8+', want: 'Passat B8' },
    { url: `q=${'x'.repeat(90)}`, want: 'x'.repeat(80) },
  ])('"$url" → "$want"', ({ url, want }) => {
    expect(readQuery(new URLSearchParams(url))).toBe(want)
  })
})

describe('toApiParams', () => {
  it('sends the search box text as q', () => {
    expect(toApiParams(emptyFilters, 'live', 1, 24, 'passat b8').toString()).toBe(
      'q=passat+b8&status=live&page=1&pageSize=24',
    )
  })

  it('sends the tab as status, euros as cents and lists as repeated parameters', () => {
    const filters = { ...emptyFilters, priceMin: 5000, priceMax: 20000, gearbox: ['automatic' as const] }
    expect(toApiParams(filters, 'ending_today', 2, 24).toString()).toBe(
      'status=ending_today&priceMin=500000&priceMax=2000000&gearbox=automatic&page=2&pageSize=24',
    )
  })

  it('turns the No reserve tab into the noReserve filter over every status', () => {
    expect(toApiParams(emptyFilters, 'no_reserve', 1, 24).toString()).toBe('noReserve=true&page=1&pageSize=24')
  })
})
