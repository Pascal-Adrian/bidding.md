// The search filters of the filter sheet, named after the GET /api/search query parameters
// in api/openapi.yaml. Prices are whole euros here; the search API call (added with the
// listing grid) converts them to cents for priceMin/priceMax.
export type Fuel = 'petrol' | 'diesel' | 'lpg' | 'hybrid' | 'plug_in_hybrid' | 'electric'
export type Gearbox = 'manual' | 'automatic'
export type Drivetrain = 'fwd' | 'rwd' | 'awd'

export type SearchFilters = {
  make?: string // the API matches one make exactly
  priceMin?: number
  priceMax?: number
  yearMin?: number
  yearMax?: number
  mileageMax?: number
  fuel: Fuel[]
  gearbox: Gearbox[]
  drivetrain: Drivetrain[]
  // Free text for now; the API takes region slugs, matched when search is wired up.
  region: string
  noReserve: boolean
}

// Same values and order as backend/internal/vehicle/domain.go.
export const FUELS: Fuel[] = ['petrol', 'diesel', 'lpg', 'hybrid', 'plug_in_hybrid', 'electric']
export const GEARBOXES: Gearbox[] = ['manual', 'automatic']
export const DRIVETRAINS: Drivetrain[] = ['fwd', 'rwd', 'awd']

// The most common makes in Moldova, as quick chips. Brand names are not translated.
export const POPULAR_MAKES = ['Volkswagen', 'Toyota', 'BMW', 'Mercedes-Benz', 'Skoda', 'Dacia', 'Hyundai']
