import { describe, expect, it } from 'vitest'
import { safeRedirect } from '@/features/auth/utils/redirect'

describe('safeRedirect', () => {
  const tests = [
    { name: 'missing', in: null, want: '/' },
    { name: 'empty', in: '', want: '/' },
    { name: 'path with query', in: '/account?tab=bids', want: '/account?tab=bids' },
    { name: 'absolute URL', in: 'https://evil.example', want: '/' },
    { name: 'protocol-relative URL', in: '//evil.example', want: '/' },
    { name: 'backslash trick', in: '/\\evil.example', want: '/' },
    { name: 'relative path', in: 'account', want: '/' },
  ]

  it.each(tests)('$name', ({ in: input, want }) => {
    expect(safeRedirect(input)).toBe(want)
  })
})
