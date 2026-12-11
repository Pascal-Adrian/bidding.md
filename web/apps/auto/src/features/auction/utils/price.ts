import { formatAmount, formatEur, formatMdlApprox, toEurMinor, type Currency, type Rates } from '@/lib/money'

// price is a listing amount as the page shows it: EUR first, then ≈ MDL (docs/design.md §1).
// Without rates (loading, or BNM unavailable) an EUR amount shows alone and a USD/MDL one in
// its own currency, since it can't be converted.
export function price(amountMinor: number, currency: Currency, rates: Rates | undefined): { main: string; sub?: string } {
  if (!rates) {
    return { main: formatAmount({ amountMinor, currency }) }
  }
  const eur = toEurMinor({ amountMinor, currency }, rates)
  return { main: formatAmount({ amountMinor: eur, currency: 'EUR' }), sub: formatMdlApprox(eur, rates) }
}

// bidPrice is an amount in the bid controls. Bids are placed in the listing's currency, so it
// comes first; the approximation follows (≈ MDL for an EUR listing, ≈ € for the others).
export function bidPrice(amountMinor: number, currency: Currency, rates: Rates | undefined): { main: string; sub?: string } {
  const main = formatAmount({ amountMinor, currency })
  if (!rates) {
    return { main }
  }
  const eur = toEurMinor({ amountMinor, currency }, rates)
  return { main, sub: currency === 'EUR' ? formatMdlApprox(eur, rates) : `≈ ${formatEur(eur)}` }
}
