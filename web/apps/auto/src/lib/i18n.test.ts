import { describe, expect, it } from 'vitest'
import en from '@/locales/en.json'
import { t } from '@/lib/i18n'

// Read at module load, as zod schemas do: works only because init is synchronous.
const atLoad = t('auth.error.emailRequired')

describe('t', () => {
  it('returns the English string for a flat dotted key', () => {
    expect(t('login.title')).toBe(en['login.title'])
  })

  it.each([
    { name: 'one placeholder', got: () => t('filters.showResultsCount', { count: 3 }), want: 'Show results · 3 filters' },
    { name: 'a pre-formatted number', got: () => t('money.mdlApprox', { amount: '284,700' }), want: '≈ 284,700 MDL' },
    { name: 'two placeholders', got: () => t('timer.dayHours', { days: 1, hours: 6 }), want: '1d 6h' },
    { name: 'no HTML escaping (React escapes)', got: () => t('money.mdlApprox', { amount: '<b>' }), want: '≈ <b> MDL' },
  ])('fills placeholders: $name', ({ got, want }) => {
    expect(got()).toBe(want)
  })

  it('is ready at module load (synchronous init)', () => {
    expect(atLoad).toBe(en['auth.error.emailRequired'])
  })

  it('rejects unknown keys at compile time', () => {
    // @ts-expect-error 'no.such.key' is not in en.json, so the build fails on it.
    t('no.such.key')
  })
})

describe('en.json', () => {
  it('has no empty strings', () => {
    expect(Object.entries(en).filter(([, value]) => value.trim() === '')).toEqual([])
  })

  it('uses {{name}} placeholders only (no single-brace leftovers)', () => {
    const single = Object.entries(en).filter(([, value]) => /(^|[^{])\{\w+\}(?!\})/.test(value))
    expect(single).toEqual([])
  })
})
