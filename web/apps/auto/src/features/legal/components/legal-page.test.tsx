import { describe, expect, it } from 'vitest'
import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { createMemoryRouter, RouterProvider } from 'react-router'
import en from '@/locales/en.json'
import { LegalPage } from '@/features/legal/components/legal-page'

function renderAt(path: string) {
  const router = createMemoryRouter(
    [
      { path: '/terms', element: <LegalPage doc="terms" /> },
      { path: '/privacy', element: <LegalPage doc="privacy" /> },
    ],
    { initialEntries: [path] },
  )
  render(<RouterProvider router={router} />)
  return { router, user: userEvent.setup() }
}

describe('LegalPage', () => {
  it('shows the terms placeholders with a table of contents', () => {
    renderAt('/terms')

    expect(screen.getByRole('tab', { name: en['legal.terms'] })).toHaveAttribute('aria-selected', 'true')
    expect(screen.getAllByRole('heading', { level: 2 })).toHaveLength(8)
    expect(screen.getByText(en['legal.terms.1.body'])).toBeInTheDocument()
    expect(screen.getByRole('link', { name: en['legal.terms.3.title'] })).toHaveAttribute('href', '#t3')
  })

  it('moves to /privacy with the switch', async () => {
    const { router, user } = renderAt('/terms')

    await user.click(screen.getByRole('tab', { name: en['legal.privacy'] }))

    expect(router.state.location.pathname).toBe('/privacy')
    expect(screen.getAllByRole('heading', { level: 2 })).toHaveLength(7)
    expect(screen.getByText(en['legal.privacy.5.body'])).toBeInTheDocument()
  })
})
