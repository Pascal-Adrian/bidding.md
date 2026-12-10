import ReconnectingWebSocket from 'partysocket/ws'

// One WebSocket per tab to GET /ws (api/openapi.yaml), shared by every live view. Pages
// subscribe to topics ("auction:<id>"); the socket opens with the first subscription and closes
// with the last. partysocket reconnects with a growing, jittered delay; on every (re)open we
// subscribe to the current topics again, because the server forgets them with the connection.

// A server frame for a topic. Auction messages carry auctionId, deal messages threadId; other
// fields depend on type.
export type LiveMessage = { type: string; auctionId?: string; threadId?: string; [key: string]: unknown }

type Listener = (message: LiveMessage) => void

const listeners = new Map<string, Set<Listener>>()
let socket: ReconnectingWebSocket | null = null

// The page's own origin, ws: or wss: like the page (the Vite proxy and Caddy forward /ws).
function socketUrl(): string {
  const url = new URL('/ws', window.location.href)
  url.protocol = url.protocol === 'https:' ? 'wss:' : 'ws:'
  return url.href
}

function send(type: 'subscribe' | 'unsubscribe', topic: string) {
  // Only on an open socket: partysocket would queue it, and the open handler sends every
  // subscription anyway, so a queued one would be sent twice.
  if (socket?.readyState === ReconnectingWebSocket.OPEN) {
    socket.send(JSON.stringify({ type, topic }))
  }
}

// topicOf routes a frame to its topic: a deal message ("thread:<id>") carries threadId, an
// auction message auctionId. Replies (subscribed, error) have neither and are dropped; the
// server logs nothing the page could fix.
function topicOf(message: LiveMessage): string | undefined {
  if (typeof message.threadId === 'string') {
    return `thread:${message.threadId}`
  }
  return typeof message.auctionId === 'string' ? `auction:${message.auctionId}` : undefined
}

function connect(): ReconnectingWebSocket {
  const ws = new ReconnectingWebSocket(socketUrl, [], {
    minReconnectionDelay: 1000 + Math.random() * 2000,
    maxReconnectionDelay: 30_000,
  })
  ws.addEventListener('open', () => {
    for (const topic of listeners.keys()) {
      send('subscribe', topic)
    }
  })
  ws.addEventListener('message', (event) => {
    let message: LiveMessage
    try {
      message = JSON.parse(String(event.data)) as LiveMessage
    } catch {
      return // not JSON: nothing the server sends
    }
    const topic = topicOf(message)
    if (topic) {
      for (const listener of listeners.get(topic) ?? []) {
        listener(message)
      }
    }
  })
  return ws
}

// subscribeTopic calls listener with every message of topic until the returned function is
// called. Several listeners may share a topic; the server is asked once.
export function subscribeTopic(topic: string, listener: Listener): () => void {
  socket ??= connect()
  let set = listeners.get(topic)
  if (!set) {
    set = new Set()
    listeners.set(topic, set)
    send('subscribe', topic)
  }
  set.add(listener)

  return () => {
    const current = listeners.get(topic)
    if (!current?.delete(listener) || current.size > 0) {
      return
    }
    listeners.delete(topic)
    send('unsubscribe', topic)
    if (listeners.size === 0) {
      socket?.close()
      socket = null
    }
  }
}
