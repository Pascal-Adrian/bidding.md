import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { act, renderHook } from '@testing-library/react'
import { useCountdown } from '@/features/auth/hooks/use-countdown'

describe('useCountdown', () => {
  beforeEach(() => vi.useFakeTimers())
  afterEach(() => vi.useRealTimers())

  it('counts down once a second, stops at 0 and restarts from the top', () => {
    const { result } = renderHook(() => useCountdown(3))
    expect(result.current.remaining).toBe(3)

    act(() => vi.advanceTimersByTime(1000))
    expect(result.current.remaining).toBe(2)

    // Each tick schedules the next one after React re-renders, which happens
    // when act() returns, so advance one second per act().
    for (let i = 0; i < 5; i++) act(() => vi.advanceTimersByTime(1000))
    expect(result.current.remaining).toBe(0)

    act(() => result.current.restart())
    expect(result.current.remaining).toBe(3)
  })
})
