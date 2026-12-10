import { describe, expect, it, vi } from 'vitest'
import { render, screen, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { createMemoryRouter, RouterProvider } from 'react-router'
import en from '@/locales/en.json'
import { AppShell } from '@/components/layout/app-shell'

function renderShell(props: Partial<Parameters<typeof AppShell>[0]> = {}) {
  const router = createMemoryRouter([
    { path: '/', element: <AppShell {...props}>Page</AppShell> },
  ])
  render(<RouterProvider router={router} />)
  return userEvent.setup()
}

describe('AppShell', () => {
  it('renders the header, the search and the five bottom-nav items', () => {
    renderShell({ activeNav: 'auctions' })

    expect(screen.getByRole('searchbox', { name: en['search.label'] })).toHaveAttribute('placeholder', en['search.placeholder'])
    const bottom = screen.getAllByRole('navigation', { name: en['nav.main'] }).find((nav) => nav.className.includes('md:hidden'))!
    const links = within(bottom).getAllByRole('link')
    expect(links.map((l) => l.textContent)).toEqual([
      en['nav.auctions'],
      en['nav.watching'],
      en['nav.sell'],
      en['nav.bids'],
      en['nav.account'],
    ])
    expect(within(bottom).getByRole('link', { name: en['nav.auctions'] })).toHaveAttribute('aria-current', 'page')
    expect(screen.getByText('Page')).toBeInTheDocument()
  })

  it('says when there are unread notifications', () => {
    renderShell({ hasUnread: true })
    expect(screen.getByRole('link', { name: `${en['header.notifications']}, ${en['header.unread']}` })).toHaveAttribute(
      'href',
      '/notifications',
    )
  })

  it('shows the filter buttons only when the page has filters', async () => {
    const onOpenFilters = vi.fn()
    const user = renderShell({ onOpenFilters, tabs: <div>Tabs</div> })

    const buttons = screen.getAllByRole('button', { name: en['search.filters'] })
    expect(buttons).toHaveLength(2) // inside the search on phone, next to the tabs on tablet
    await user.click(buttons[0])
    expect(onOpenFilters).toHaveBeenCalledOnce()
  })

  it('has no filter buttons otherwise', () => {
    renderShell()
    expect(screen.queryByRole('button', { name: en['search.filters'] })).not.toBeInTheDocument()
  })
})
