import { describe, expect, it } from 'vitest'
import { render, screen } from '@testing-library/react'
import { MemoryRouter } from 'react-router'
import en from '@/locales/en.json'
import { HowItWorksPage } from '@/features/how-it-works/components/how-it-works-page'

describe('HowItWorksPage', () => {
  it('explains buying and selling in numbered steps, with a way to start each', () => {
    render(
      <MemoryRouter>
        <HowItWorksPage />
      </MemoryRouter>,
    )
    expect(screen.getByRole('heading', { level: 1, name: en['how.title'] })).toBeInTheDocument()
    const buying = screen.getByRole('region', { name: en['how.buy.title'] })
    expect(buying.querySelectorAll('ol > li')).toHaveLength(4)
    expect(screen.getByRole('link', { name: en['how.buy.cta'] })).toHaveAttribute('href', '/')
    expect(screen.getByRole('link', { name: en['how.sell.cta'] })).toHaveAttribute('href', '/sell')
    expect(screen.getByText(en['how.know.antiSniping'])).toBeInTheDocument()
  })
})
