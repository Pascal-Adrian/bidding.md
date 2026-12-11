import { useEffect, useState } from 'react'

// useNow returns the current time and re-renders every intervalMs, for countdowns.
// One clock per list (not one per card) keeps every timer on the same tick.
export function useNow(intervalMs = 1000): Date {
  const [now, setNow] = useState(() => new Date())
  useEffect(() => {
    const id = setInterval(() => setNow(new Date()), intervalMs)
    return () => clearInterval(id)
  }, [intervalMs])
  return now
}
