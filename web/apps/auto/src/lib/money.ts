import { t } from '@/lib/i18n'

// Money is stored as integer minor units (cents, bani) plus an ISO currency code,
// never as a float (CLAUDE.md, docs/design.md §3).
export type Currency = 'EUR' | 'USD' | 'MDL'

export type Money = {
  amountMinor: number
  currency: Currency
}

// BNM official rates: lei for one unit of each currency, e.g. { EUR: 19.5, USD: 17.9 }.
export type Rates = {
  mdlPerEur: number
  mdlPerUsd: number
}

// The English UI uses en-US grouping: 14,600.
const eurFormat = new Intl.NumberFormat('en-US', {
  style: 'currency',
  currency: 'EUR',
  maximumFractionDigits: 0,
  minimumFractionDigits: 0,
})

const groupedFormat = new Intl.NumberFormat('en-US', { maximumFractionDigits: 0 })

// toEurMinor converts a listing's amount to EUR cents for display.
// USD goes through MDL because BNM publishes both rates in lei.
export function toEurMinor({ amountMinor, currency }: Money, rates: Rates): number {
  switch (currency) {
    case 'EUR':
      return amountMinor
    case 'MDL':
      return Math.round(amountMinor / rates.mdlPerEur)
    case 'USD':
      return Math.round((amountMinor * rates.mdlPerUsd) / rates.mdlPerEur)
  }
}

// formatEur formats EUR cents as whole euros: 1460000 → "€14,600".
export function formatEur(eurMinor: number): string {
  return eurFormat.format(Math.round(eurMinor / 100))
}

// formatMdlApprox formats the approximate lei value of EUR cents, rounded to the
// nearest 100 lei: 1460000 at 19.5 → "≈ 284,700 MDL".
export function formatMdlApprox(eurMinor: number, rates: Rates): string {
  const lei = (eurMinor / 100) * rates.mdlPerEur
  const rounded = Math.round(lei / 100) * 100
  return t('money.mdlApprox', { amount: groupedFormat.format(rounded) })
}

// formatPrice returns both parts of a price as shown everywhere in the UI:
// EUR first, then the muted lei conversion.
export function formatPrice(money: Money, rates: Rates): { eur: string; mdl: string } {
  const eurMinor = toEurMinor(money, rates)
  return { eur: formatEur(eurMinor), mdl: formatMdlApprox(eurMinor, rates) }
}

const wholeFormats: Record<Currency, Intl.NumberFormat> = {
  EUR: eurFormat,
  USD: new Intl.NumberFormat('en-US', { style: 'currency', currency: 'USD', maximumFractionDigits: 0 }),
  MDL: new Intl.NumberFormat('en-US', { style: 'currency', currency: 'MDL', currencyDisplay: 'code', maximumFractionDigits: 0 }),
}

// formatAmount formats an amount in its own currency, whole units: "€14,700", "$15,000",
// "MDL 284,700". Bids are placed in the listing's currency, so bid inputs use it.
export function formatAmount({ amountMinor, currency }: Money): string {
  return wholeFormats[currency].format(Math.round(amountMinor / 100))
}

// CURRENCY_SYMBOL is the prefix of a bid input.
export const CURRENCY_SYMBOL: Record<Currency, string> = { EUR: '€', USD: '$', MDL: 'MDL' }
