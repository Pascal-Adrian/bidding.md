import { http, HttpResponse } from 'msw'
import { describe, expect, it } from 'vitest'
import { screen } from '@testing-library/react'
import { HealthStatus } from '@/features/health/components/health-status'
import { server } from '@/testing/mocks/server'
import { renderWithProviders } from '@/testing/test-utils'
import en from '@/locales/en.json'

describe('HealthStatus', () => {
  const tests = [
    {
      name: 'backend and database up',
      response: () => HttpResponse.json({ status: 'ok', db: 'ok' }),
      want: en['health.ok'],
    },
    {
      name: 'database down (503)',
      response: () => HttpResponse.json({ status: 'unavailable', db: 'down' }, { status: 503 }),
      want: en['health.down'],
    },
  ]

  it.each(tests)('shows the status when $name', async ({ response, want }) => {
    server.use(http.get('/api/health', response))

    renderWithProviders(<HealthStatus />)

    expect(screen.getByRole('status')).toHaveTextContent(en['health.checking'])
    expect(await screen.findByText(want)).toBeInTheDocument()
  })

  it('checks again when the button is clicked', async () => {
    let calls = 0
    server.use(
      http.get('/api/health', () => {
        calls++
        return HttpResponse.json({ status: 'ok', db: 'ok' })
      }),
    )

    const { user } = renderWithProviders(<HealthStatus />)
    const button = screen.getByRole('button', { name: en['health.recheck'] })

    await screen.findByText(en['health.ok'])
    await user.click(button)

    await screen.findByText(en['health.ok'])
    expect(calls).toBe(2)
  })

  it('shows down when a re-check fails after an earlier success', async () => {
    let calls = 0
    server.use(
      http.get('/api/health', () => {
        calls++
        return calls === 1
          ? HttpResponse.json({ status: 'ok', db: 'ok' })
          : HttpResponse.json({ status: 'unavailable', db: 'down' }, { status: 503 })
      }),
    )

    const { user } = renderWithProviders(<HealthStatus />)
    await screen.findByText(en['health.ok'])

    await user.click(screen.getByRole('button', { name: en['health.recheck'] }))

    expect(await screen.findByText(en['health.down'])).toBeInTheDocument()
  })
})
