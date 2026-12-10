import { describe, expect, it } from 'vitest'
import { screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { MemoryRouter, Route, Routes, useLocation } from 'react-router'
import { Header } from '@/components/layout/header'
import { renderWithProviders } from '@/testing/test-utils'
import en from '@/locales/en.json'

function Location() {
  const { pathname, search } = useLocation()
  return <output aria-label="location">{pathname + search}</output>
}

function renderAt(url: string) {
  return renderWithProviders(
    <MemoryRouter initialEntries={[url]}>
      <Header />
      <Routes>
        <Route path="*" element={<Location />} />
      </Routes>
    </MemoryRouter>,
  )
}

describe('Header search box', () => {
  it('searches the auctions page and keeps its tab and filters', async () => {
    renderAt('/?tab=results&make=BMW&q=old')
    const box = screen.getByRole('searchbox', { name: en['search.label'] })
    expect(box).toHaveValue('old')

    await userEvent.clear(box)
    await userEvent.type(box, '  Passat B8 {Enter}')
    expect(screen.getByRole('status', { name: 'location' })).toHaveTextContent('/?tab=results&make=BMW&q=Passat+B8')
  })

  it('opens the auctions page from another page, and an empty box clears the search', async () => {
    renderAt('/notifications?page=2')
    const box = screen.getByRole('searchbox', { name: en['search.label'] })
    expect(box).toHaveValue('')
    await userEvent.type(box, 'golf{Enter}')
    expect(screen.getByRole('status', { name: 'location' })).toHaveTextContent(/^\/\?q=golf$/)

    await userEvent.clear(screen.getByRole('searchbox', { name: en['search.label'] }))
    await userEvent.type(screen.getByRole('searchbox', { name: en['search.label'] }), '{Enter}')
    expect(screen.getByRole('status', { name: 'location' })).toHaveTextContent(/^\/$/)
  })
})
