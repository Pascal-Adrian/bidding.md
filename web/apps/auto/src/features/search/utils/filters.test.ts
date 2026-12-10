import { describe, expect, it } from 'vitest'
import { countFilters, emptyFilters, parseWhole, toggle } from '@/features/search/utils/filters'

describe('countFilters', () => {
  const cases = [
    { name: 'nothing set', filters: emptyFilters, want: 0 },
    { name: 'each chip counts', filters: { ...emptyFilters, fuel: ['diesel', 'hybrid'] as const, gearbox: ['automatic'] as const }, want: 3 },
    { name: 'fields and toggle', filters: { ...emptyFilters, make: 'BMW', priceMax: 20000, noReserve: true }, want: 3 },
    { name: 'blank region does not count', filters: { ...emptyFilters, region: '  ' }, want: 0 },
    { name: 'zero is a value', filters: { ...emptyFilters, priceMin: 0 }, want: 1 },
  ]

  it.each(cases)('$name', ({ filters, want }) => {
    expect(countFilters({ ...filters, fuel: [...filters.fuel], gearbox: [...filters.gearbox] })).toBe(want)
  })
})

describe('toggle', () => {
  it('adds a missing value and removes a present one', () => {
    expect(toggle(['a'], 'b')).toEqual(['a', 'b'])
    expect(toggle(['a', 'b'], 'a')).toEqual(['b'])
  })
})

describe('parseWhole', () => {
  const cases = [
    { text: '', want: undefined },
    { text: '150000', want: 150000 },
    { text: '150,000', want: 150000 },
    { text: '150 000', want: 150000 },
    { text: 'abc', want: undefined },
    { text: '-5', want: undefined },
  ]

  it.each(cases)('"$text" → $want', ({ text, want }) => {
    expect(parseWhole(text)).toBe(want)
  })
})
