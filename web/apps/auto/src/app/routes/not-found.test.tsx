import { describe, expect, it } from 'vitest'
import { screen } from '@testing-library/react'
import { createMemoryRouter, RouterProvider } from 'react-router'
import en from '@/locales/en.json'
import { NotFoundRoute } from '@/app/routes/not-found'
import { renderWithProviders } from '@/testing/test-utils'

describe('NotFoundRoute', () => {
  it('says the page is missing and links home; the header has no separate Results link', async () => {
    // A data router: the header's search box is a router <Form>.
    const router = createMemoryRouter([{ path: '*', Component: NotFoundRoute }], { initialEntries: ['/no-such-page'] })
    renderWithProviders(<RouterProvider router={router} />)
    expect(await screen.findByRole('heading', { level: 1, name: en['notFound.title'] })).toBeInTheDocument()
    expect(screen.getByRole('link', { name: en['notFound.home'] })).toHaveAttribute('href', '/')
    // Results is a tab of the auctions page, not a header link.
    expect(screen.queryByRole('link', { name: en['tabs.results'] })).not.toBeInTheDocument()
    expect(screen.getByRole('link', { name: en['nav.howItWorks'] })).toHaveAttribute('href', '/how-it-works')
  })
})
