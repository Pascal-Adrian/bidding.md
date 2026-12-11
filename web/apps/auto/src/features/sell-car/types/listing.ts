import type { Currency } from '@/lib/money'

// Types of the seller's listing endpoints (api/openapi.yaml CarListing, CarListingRequest,
// Photo, DecodedVin). Amounts are minor units; times are ISO strings.

export type Fuel = 'petrol' | 'diesel' | 'lpg' | 'hybrid' | 'plug_in_hybrid' | 'electric'
export type Gearbox = 'manual' | 'automatic'
export type Drivetrain = 'fwd' | 'rwd' | 'awd'
export type Steering = 'left' | 'right'
export type Color =
  | 'black'
  | 'white'
  | 'silver'
  | 'grey'
  | 'blue'
  | 'red'
  | 'green'
  | 'brown'
  | 'beige'
  | 'yellow'
  | 'orange'
  | 'other'
export type ListingStatus = 'draft' | 'pending_review' | 'approved' | 'rejected'
// The sell form offers the two auction types of the design; buy_it_now has no form yet.
export type ListingType = 'english_auction' | 'reserve_auction' | 'buy_it_now'

export type Car = {
  make: string
  model: string
  year: number
  mileageKm: number
  fuel: Fuel
  gearbox: Gearbox
  drivetrain: Drivetrain
  body: string
  engineCc: number
  powerHp: number
  color: Color
  vin: string
  steering: Steering
  region: string
  sector: string
  highlights: string
}

export type ListingPhoto = {
  id: string
  url: string
  position: number
  width: number
  height: number
}

export type CarListing = {
  id: string
  status: ListingStatus
  rejectionReason?: string
  type: ListingType
  title: string
  description: string
  currency: Currency
  startPrice?: number
  reservePrice?: number
  buyNowPrice?: number
  createdAt: string
  startsAt?: string
  endsAt?: string
  car: Car
  photos: ListingPhoto[]
}

export type CarListingRequest = Car & {
  type: ListingType
  currency: Currency
  startPrice: number
  reservePrice?: number
  description: string
  startsAt: string
  endsAt: string
}

export type DecodedVin = Partial<Pick<Car, 'make' | 'model' | 'year' | 'fuel' | 'gearbox' | 'drivetrain' | 'body' | 'engineCc' | 'powerHp'>> & {
  vin: string
  filled: string[]
}
