import { describe, expect, it } from 'vitest'
import { parseBid } from '@/features/auction/utils/bid'

describe('parseBid', () => {
  it.each([
    ['5200', 520_000],
    ['5,200', 520_000],
    ['5 200', 520_000],
    [' 14,900 ', 1_490_000],
    // "." is the decimal point, not a thousands separator: never 100 times the amount.
    ['5200.50', 520_050],
    ['5200.5', 520_050],
    ['5200.00', 520_000],
    ['5,200.75', 520_075],
  ])('%j → %d minor units', (text, want) => {
    expect(parseBid(text)).toBe(want)
  })

  it.each(['', 'abc', '5200.505', '52.00.00', '-100', '1e5', '.50', '5200.'])('refuses %j', (text) => {
    expect(parseBid(text)).toBeUndefined()
  })
})
