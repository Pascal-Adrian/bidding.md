import { setupServer } from 'msw/node'
import { handlers } from '@/testing/mocks/handlers'

// server intercepts fetch calls made during tests (Node side of MSW).
export const server = setupServer(...handlers)
