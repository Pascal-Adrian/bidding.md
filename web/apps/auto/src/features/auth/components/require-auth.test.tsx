import { http, HttpResponse } from 'msw'
import { describe, expect, it } from 'vitest'
import { screen } from '@testing-library/react'
import { createMemoryRouter, RouterProvider, useLocation } from 'react-router'
import { RequireAuth } from '@/features/auth/components/require-auth'
import type { User } from '@/features/auth/types/user'
import { server } from '@/testing/mocks/server'
import { renderWithProviders } from '@/testing/test-utils'

const user: User = {
  id: '0b9f6c1e-6f5a-4c3e-9a51-2d7e8f1a0c11',
  email: 'ion@example.md',
  role: 'user',
  emailVerified: true,
  phoneVerified: false,
  createdAt: '2026-12-01T10:00:00Z',
  displayName: '',
  city: '',
}

function LoginStub() {
  const location = useLocation()
  return <p>login page {location.search}</p>
}

function renderAt(path: string) {
  const router = createMemoryRouter(
    [
      { element: <RequireAuth />, children: [{ path: '/account', element: <p>account page</p> }] },
      { path: '/login', element: <LoginStub /> },
    ],
    { initialEntries: [path] },
  )
  return renderWithProviders(<RouterProvider router={router} />)
}

describe('RequireAuth', () => {
  it('renders the page when there is a session', async () => {
    server.use(http.get('/api/auth/me', () => HttpResponse.json(user)))

    renderAt('/account')

    expect(await screen.findByText('account page')).toBeInTheDocument()
  })

  it('sends an anonymous visitor to /login with the page to come back to', async () => {
    renderAt('/account?tab=bids')

    expect(await screen.findByText('login page ?redirectTo=%2Faccount%3Ftab%3Dbids')).toBeInTheDocument()
  })
})
