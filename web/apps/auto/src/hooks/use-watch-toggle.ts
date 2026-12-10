import { useState } from 'react'
import { useSetWatchedMutation } from '@/lib/watchlist-api'

// useWatchToggle keeps the hearts of a list of cards: the server's `watched` value, overridden
// at once by the user's click (optimistic) and put back if the request fails. The search
// pages aren't refetched for a heart.
export function useWatchToggle() {
  const [overrides, setOverrides] = useState<Record<string, boolean>>({})
  const [setWatched] = useSetWatchedMutation()

  const isWatched = (listingId: string, fromServer: boolean) => overrides[listingId] ?? fromServer

  const toggle = async (listingId: string, fromServer: boolean) => {
    const next = !isWatched(listingId, fromServer)
    setOverrides((o) => ({ ...o, [listingId]: next }))
    try {
      await setWatched({ listingId, watched: next }).unwrap()
    } catch {
      setOverrides((o) => ({ ...o, [listingId]: !next }))
    }
  }

  return { isWatched, toggle }
}
