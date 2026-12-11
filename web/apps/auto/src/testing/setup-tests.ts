import '@testing-library/jest-dom/vitest'
import { cleanup } from '@testing-library/react'
import { afterAll, afterEach, beforeAll } from 'vitest'
import { server } from '@/testing/mocks/server'

// jsdom has no ResizeObserver; Radix measures some parts with it (Switch inside a form).
// Nothing in the tests depends on sizes, so a no-op is enough.
globalThis.ResizeObserver ??= class {
  observe() {}
  unobserve() {}
  disconnect() {}
}

// Fail a test that calls an endpoint (or opens a WebSocket) without a handler
// instead of hitting the network.
beforeAll(() => server.listen({ onUnhandledFrame: 'error' }))

afterEach(() => {
  cleanup()
  server.resetHandlers()
})

afterAll(() => server.close())
