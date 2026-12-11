import type { SearchFilters } from '@/features/search/types/filters'

export const emptyFilters: SearchFilters = {
  fuel: [],
  gearbox: [],
  drivetrain: [],
  region: '',
  noReserve: false,
}

// countFilters is the N of "Show results · N filters": each selected chip counts once,
// and so does each filled field and the "No reserve only" toggle.
export function countFilters(f: SearchFilters): number {
  const fields = [f.make, f.priceMin, f.priceMax, f.yearMin, f.yearMax, f.mileageMax]
  return (
    fields.filter((v) => v !== undefined).length +
    f.fuel.length +
    f.gearbox.length +
    f.drivetrain.length +
    (f.region.trim() ? 1 : 0) +
    (f.noReserve ? 1 : 0)
  )
}

// toggle adds value to list, or removes it if it is already there.
export function toggle<T>(list: T[], value: T): T[] {
  return list.includes(value) ? list.filter((v) => v !== value) : [...list, value]
}

// parseWhole reads a number field: digits only (spaces and thousands commas are ignored),
// empty → undefined.
export function parseWhole(text: string): number | undefined {
  const digits = text.replace(/[\s,.]/g, '')
  if (!/^\d+$/.test(digits)) {
    return undefined
  }
  return Number(digits)
}
