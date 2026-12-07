import { useEffect, useState } from 'react'

// useCountdown counts down from seconds to 0, one tick per second. restart()
// starts it again from the top, e.g. after a new code was sent.
export function useCountdown(seconds: number) {
  const [remaining, setRemaining] = useState(seconds)

  useEffect(() => {
    if (remaining <= 0) return
    const id = setTimeout(() => setRemaining(remaining - 1), 1000)
    return () => clearTimeout(id)
  }, [remaining])

  return { remaining, restart: () => setRemaining(seconds) }
}
