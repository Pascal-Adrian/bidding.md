import { describe, expect, it } from 'vitest'
import { formatEur, formatMdlApprox, formatPrice, toEurMinor, type Money, type Rates } from '@/lib/money'

const rates: Rates = { mdlPerEur: 19.5, mdlPerUsd: 18 }

describe('formatEur', () => {
  const cases = [
    { eurMinor: 1460000, want: '€14,600' },
    { eurMinor: 0, want: '€0' },
    { eurMinor: 9900, want: '€99' },
    { eurMinor: 1460049, want: '€14,600' }, // cents are dropped…
    { eurMinor: 1460050, want: '€14,601' }, // …by rounding, not truncating
    { eurMinor: 125000000, want: '€1,250,000' },
  ]

  it.each(cases)('formats $eurMinor as $want', ({ eurMinor, want }) => {
    expect(formatEur(eurMinor)).toBe(want)
  })
})

describe('formatMdlApprox', () => {
  const cases = [
    { name: 'design example', eurMinor: 1460000, want: '≈ 284,700 MDL' },
    { name: 'rounds down to 100 lei', eurMinor: 1000200, want: '≈ 195,000 MDL' }, // 195,039 lei
    { name: 'rounds up to 100 lei', eurMinor: 1000300, want: '≈ 195,100 MDL' }, // 195,058.5 lei
    { name: 'zero', eurMinor: 0, want: '≈ 0 MDL' },
  ]

  it.each(cases)('$name', ({ eurMinor, want }) => {
    expect(formatMdlApprox(eurMinor, rates)).toBe(want)
  })
})

describe('toEurMinor', () => {
  const cases: { name: string; money: Money; want: number }[] = [
    { name: 'EUR stays as is', money: { amountMinor: 1460000, currency: 'EUR' }, want: 1460000 },
    { name: 'MDL divides by the EUR rate', money: { amountMinor: 28470000, currency: 'MDL' }, want: 1460000 },
    { name: 'USD goes through MDL', money: { amountMinor: 1300000, currency: 'USD' }, want: 1200000 },
    { name: 'rounds to whole cents', money: { amountMinor: 100, currency: 'MDL' }, want: 5 }, // 5.13 cents
  ]

  it.each(cases)('$name', ({ money, want }) => {
    expect(toEurMinor(money, rates)).toBe(want)
  })
})

describe('formatPrice', () => {
  it('shows a USD listing in EUR with the lei conversion', () => {
    expect(formatPrice({ amountMinor: 1300000, currency: 'USD' }, rates)).toEqual({
      eur: '€12,000',
      mdl: '≈ 234,000 MDL',
    })
  })
})
