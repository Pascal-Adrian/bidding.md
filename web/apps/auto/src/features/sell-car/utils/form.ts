import { z } from 'zod'
import { CHISINAU_SECTORS, REGIONS } from '@/config/regions'
import type { ListingCardData } from '@/components/listing-card'
import type {
  CarListing,
  CarListingRequest,
  Color,
  Drivetrain,
  Fuel,
  Gearbox,
  Steering,
} from '@/features/sell-car/types/listing'
import { DURATIONS, durationOf, proposedSchedule, type Duration } from '@/features/sell-car/utils/schedule'
import { toEurMinor, type Currency, type Rates } from '@/lib/money'
import { t } from '@/lib/i18n'

// The sell form keeps every field as the text the seller typed (inputs give strings), checks it
// with the step's zod schema, and converts to the API's numbers only in toRequest. The rules are
// the server's (CarListingBuilder.Build in backend/internal/vehicle/builder.go and catalog's
// price checks), so a step that passes here is accepted there.

export const FUELS: Fuel[] = ['petrol', 'diesel', 'lpg', 'hybrid', 'plug_in_hybrid', 'electric']
export const GEARBOXES: Gearbox[] = ['manual', 'automatic']
export const DRIVETRAINS: Drivetrain[] = ['fwd', 'rwd', 'awd']
export const STEERINGS: Steering[] = ['left', 'right']
export const COLORS: Color[] = ['black', 'white', 'silver', 'grey', 'blue', 'red', 'green', 'brown', 'beige', 'yellow', 'orange', 'other']
// The body-type categories under Cars (seeded in db/migrations; GET /api/categories).
export const BODIES = ['sedan', 'hatchback', 'wagon', 'suv', 'coupe', 'convertible', 'minivan', 'pickup', 'van'] as const
export const CURRENCIES: Currency[] = ['EUR', 'USD', 'MDL']

const MIN_YEAR = 1950
const MAX_MILEAGE = 2_000_000
const MAX_PRICE = 100_000_000 // whole units; catalog.MaxPriceMinor / 100
const VIN = /^[A-HJ-NPR-Z0-9]{17}$/

// whole reads a whole number typed with or without grouping ("16,000", "16 000"); NaN otherwise.
export function whole(text: string): number {
  const digits = text.replace(/[\s,]/g, '')
  return /^\d{1,12}$/.test(digits) ? Number(digits) : Number.NaN
}

const required = (max: number) =>
  z
    .string()
    .trim()
    .min(1, t('sell.error.required'))
    .max(max, t('sell.error.tooLong', { max }))

const oneOf = (values: readonly string[]) => z.string().refine((v) => values.includes(v), t('sell.error.required'))

const between = (min: number, max: number, message: string) =>
  z.string().refine((v) => {
    const n = whole(v)
    return n >= min && n <= max
  }, message)

export function carSchema(now: Date) {
  const maxYear = now.getFullYear() + 1 // next year's models are sold in autumn
  return z
    .object({
      vin: z
        .string()
        .trim()
        .toUpperCase()
        .regex(VIN, t('sell.error.vin')),
      make: required(40),
      model: required(60),
      year: between(MIN_YEAR, maxYear, t('sell.error.year', { min: MIN_YEAR, max: maxYear })),
      mileageKm: between(0, MAX_MILEAGE, t('sell.error.mileage')),
      fuel: oneOf(FUELS),
      gearbox: oneOf(GEARBOXES),
      drivetrain: oneOf(DRIVETRAINS),
      body: oneOf(BODIES),
      engineCc: z.string(),
      powerHp: between(1, 2000, t('sell.error.power')),
      color: oneOf(COLORS),
      steering: oneOf(STEERINGS),
      region: oneOf(REGIONS.map((r) => r.slug)),
      sector: z.string().trim().max(60, t('sell.error.tooLong', { max: 60 })),
      highlights: z.string().trim().max(100, t('sell.error.tooLong', { max: 100 })),
      description: z.string(),
    })
    .superRefine((car, ctx) => {
      const cc = whole(car.engineCc)
      if (car.fuel === 'electric' ? cc !== 0 && car.engineCc.trim() !== '' : !(cc >= 50 && cc <= 10000)) {
        ctx.addIssue({
          code: 'custom',
          path: ['engineCc'],
          message: t(car.fuel === 'electric' ? 'sell.error.engineElectric' : 'sell.error.engine'),
        })
      }
      if (car.region === 'chisinau' && !CHISINAU_SECTORS.some((s) => s.slug === car.sector)) {
        ctx.addIssue({ code: 'custom', path: ['sector'], message: t('sell.error.sector') })
      }
    })
}

export type CarValues = z.input<ReturnType<typeof carSchema>>

export const priceSchema = z
  .object({
    currency: z.enum(['EUR', 'USD', 'MDL']),
    startPrice: between(1, MAX_PRICE, t('sell.error.price')),
    reserve: z.enum(['none', 'reserve']),
    reservePrice: z.string(),
    duration: z.enum(['7', '10', '14']),
  })
  .superRefine((p, ctx) => {
    if (p.reserve !== 'reserve') return
    const reserve = whole(p.reservePrice)
    if (!(reserve <= MAX_PRICE && reserve > whole(p.startPrice))) {
      ctx.addIssue({ code: 'custom', path: ['reservePrice'], message: t('sell.error.reserveAbove') })
    }
  })

export type PriceValues = z.input<typeof priceSchema>

export const emptyCar: CarValues = {
  vin: '',
  make: '',
  model: '',
  year: '',
  mileageKm: '',
  fuel: '',
  gearbox: '',
  drivetrain: '',
  body: '',
  engineCc: '',
  powerHp: '',
  color: '',
  steering: 'left',
  region: '',
  sector: '',
  highlights: '',
  description: '',
}

export const emptyPrice: PriceValues = { currency: 'EUR', startPrice: '', reserve: 'none', reservePrice: '', duration: '7' }

const grouped = new Intl.NumberFormat('en-US', { maximumFractionDigits: 0 })
const units = (minor: number | undefined) => (minor ? grouped.format(Math.round(minor / 100)) : '')

// fromListing turns a stored listing back into the form's text values.
export function fromListing(l: CarListing): { car: CarValues; price: PriceValues } {
  const c = l.car
  return {
    car: {
      vin: c.vin,
      make: c.make,
      model: c.model,
      year: String(c.year),
      mileageKm: String(c.mileageKm),
      fuel: c.fuel,
      gearbox: c.gearbox,
      drivetrain: c.drivetrain,
      body: c.body,
      engineCc: c.fuel === 'electric' ? '' : String(c.engineCc),
      powerHp: String(c.powerHp),
      color: c.color,
      steering: c.steering,
      region: c.region,
      sector: c.sector,
      highlights: c.highlights,
      description: l.description,
    },
    price: {
      currency: l.currency,
      startPrice: units(l.startPrice),
      reserve: l.reservePrice ? 'reserve' : 'none',
      reservePrice: units(l.reservePrice),
      duration: String(durationOf(l.startsAt, l.endsAt)) as PriceValues['duration'],
    },
  }
}

// toRequest builds the whole CarListingRequest from two valid steps. The auction window is
// proposed afresh on every save, so a draft saved last week never proposes a start in the past.
export function toRequest(car: CarValues, price: PriceValues, now: Date): CarListingRequest {
  const hasReserve = price.reserve === 'reserve'
  const { startsAt, endsAt } = proposedSchedule(Number(price.duration) as Duration, now)
  return {
    type: hasReserve ? 'reserve_auction' : 'english_auction',
    currency: price.currency,
    startPrice: whole(price.startPrice) * 100,
    ...(hasReserve && { reservePrice: whole(price.reservePrice) * 100 }),
    startsAt: startsAt.toISOString(),
    endsAt: endsAt.toISOString(),
    make: car.make.trim(),
    model: car.model.trim(),
    year: whole(car.year),
    mileageKm: whole(car.mileageKm),
    fuel: car.fuel as Fuel,
    gearbox: car.gearbox as Gearbox,
    drivetrain: car.drivetrain as Drivetrain,
    body: car.body,
    engineCc: car.fuel === 'electric' ? 0 : whole(car.engineCc),
    powerHp: whole(car.powerHp),
    color: car.color as Color,
    vin: car.vin.trim().toUpperCase(),
    steering: car.steering as Steering,
    region: car.region,
    sector: car.region === 'chisinau' ? car.sector : car.sector.trim(),
    highlights: car.highlights.trim(),
    description: car.description,
  }
}

// carTitle is the listing title the server derives ("2018 Volkswagen Passat B8").
export function carTitle(car: Pick<CarValues, 'year' | 'make' | 'model'>): string {
  return [car.year, car.make.trim(), car.model.trim()].filter(Boolean).join(' ')
}

// previewCard is the desktop preview: the ListingCard as buyers will see it before the start.
export function previewCard(
  car: CarValues,
  price: PriceValues,
  photoUrl: string | null,
  rates: Rates | undefined,
  now: Date,
): ListingCardData {
  const start = whole(price.startPrice)
  const amountMinor = Number.isNaN(start) ? 0 : start * 100
  const { startsAt, endsAt } = proposedSchedule(Number(price.duration) as Duration, now)
  return {
    auctionId: null,
    title: carTitle(car) || t('sell.preview.untitled'),
    highlights: car.highlights.trim(),
    region: car.region,
    sector: car.sector,
    photoUrl,
    status: 'upcoming',
    startsAt: startsAt.toISOString(),
    endsAt: endsAt.toISOString(),
    // Without rates only a EUR price can be shown as EUR.
    priceEur: rates ? toEurMinor({ amountMinor, currency: price.currency }, rates) : price.currency === 'EUR' ? amountMinor : 0,
    priceIsBid: false,
    noReserve: price.reserve === 'none',
  }
}

export { DURATIONS }
