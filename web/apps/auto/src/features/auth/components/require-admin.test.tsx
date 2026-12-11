import { http, HttpResponse } from 'msw'
import { describe, expect, it } from 'vitest'
import { screen } from '@testing-library/react'
import { createMemoryRouter, RouterProvider } from 'react-router'
import { RequireAdmin } from '@/features/auth/components/require-admin'
import { RequireAuth } from '@/features/auth/components/require-auth'
import type { User } from '@/features/auth/types/user'
import { server } from '@/testing/mocks/server'
import { renderWithProviders } from '@/testing/test-utils'

const user: User = {
  id: '0b9f6c1e-6f5a-4c3e-9a51-2d7e8f1a0c11',
  email: 'ion@example.md',
  role: 'user',
  emailVerified: true,
  phoneVerified: true,
  createdAt: '2026-12-01T10:00:00Z',
  displayName: '',
  city: '',
}

function renderAdmin() {
  const router = createMemoryRouter(
    [
      {
        element: <RequireAuth />,
        children: [{ element: <RequireAdmin />, children: [{ path: '/admin', element: <p>admin page</p> }] }],
      },
      { path: '/', element: <p>auctions page</p> },
    ],
    { initialEntries: ['/admin'] },
  )
  return renderWithProviders(<RouterProvider router={router} />)
}

describe('RequireAdmin', () => {
  it('lets an admin in', async () => {
    server.use(http.get('/api/auth/me', () => HttpResponse.json({ ...user, role: 'admin' })))
    renderAdmin()
    expect(await screen.findByText('admin page')).toBeInTheDocument()
  })

  it('sends other users to the auctions page', async () => {
    server.use(http.get('/api/auth/me', () => HttpResponse.json(user)))
    renderAdmin()
    expect(await screen.findByText('auctions page')).toBeInTheDocument()
  })
})
