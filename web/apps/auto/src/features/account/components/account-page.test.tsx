import { describe, expect, it, vi } from 'vitest'
import { screen, waitFor, within } from '@testing-library/react'
import { http, HttpResponse } from 'msw'
import { MemoryRouter } from 'react-router'
import en from '@/locales/en.json'
import { AccountPage } from '@/features/account/components/account-page'
import type { Account, DeviceSession } from '@/features/account/types/account'
import { server } from '@/testing/mocks/server'
import { renderWithProviders } from '@/testing/test-utils'

const account: Account = {
  id: 'u1', email: 'andrei@example.md', role: 'user', phone: '+37369987421', emailVerified: true, phoneVerified: true,
  createdAt: '2026-12-01T10:00:00Z', displayName: 'Andrei Nistor', city: 'Chișinău',
  notifications: { outbid: true, watched: true, results: true, news: false },
}

const sessions: DeviceSession[] = [
  { id: 's1', browser: 'Firefox 133', os: 'Linux', kind: 'desktop', ip: '192.0.2.1', createdAt: '2026-12-10T08:00:00Z', lastSeenAt: '2026-12-10T12:00:00Z', current: true },
  { id: 's2', browser: 'Chrome 131', os: 'Android 14', kind: 'mobile', ip: '192.0.2.9', createdAt: '2026-12-08T08:00:00Z', lastSeenAt: '2026-12-09T12:00:00Z', current: false },
]

function serve() {
  const prefs: unknown[] = []
  const signedOut: string[] = []
  server.use(
    http.get('/api/me', () => HttpResponse.json(account)),
    http.get('/api/me/sessions', () => HttpResponse.json({ sessions })),
    http.put('/api/me/notifications', async ({ request }) => {
      const body = await request.json()
      prefs.push(body)
      return HttpResponse.json({ ...account, notifications: body })
    }),
    http.delete('/api/me/sessions/:id', ({ params }) => {
      signedOut.push(String(params.id))
      return new HttpResponse(null, { status: 204 })
    }),
  )
  return { prefs, signedOut }
}

function renderPage(onDeleted = vi.fn()) {
  return renderWithProviders(
    <MemoryRouter>
      <AccountPage onLogOut={vi.fn()} onDeleted={onDeleted} />
    </MemoryRouter>,
  )
}

describe('AccountPage', () => {
  it('shows the profile, the confirmed contacts and the devices', async () => {
    serve()
    renderPage()
    expect(await screen.findByText('Andrei Nistor')).toBeInTheDocument()
    expect(screen.getByText('Member since December 2026')).toBeInTheDocument()
    expect(screen.getAllByText(en['settings.confirmed'])).toHaveLength(2)
    expect(await screen.findByText('Firefox 133 · Linux')).toBeInTheDocument()
    expect(screen.getByText(/This device/)).toBeInTheDocument()
  })

  it('saves a notification switch at once', async () => {
    const api = serve()
    const { user } = renderPage()
    const news = await screen.findByRole('switch', { name: en['settings.notify.news'] })
    expect(news).toHaveAttribute('aria-checked', 'false')

    await user.click(news)
    await waitFor(() => expect(api.prefs).toEqual([{ outbid: true, watched: true, results: true, news: true }]))
    await waitFor(() => expect(screen.getByRole('switch', { name: en['settings.notify.news'] })).toHaveAttribute('aria-checked', 'true'))
  })

  it('signs another device out', async () => {
    const api = serve()
    const { user } = renderPage()
    await user.click(await screen.findByRole('button', { name: 'Sign out Chrome 131 · Android 14' }))
    await waitFor(() => expect(api.signedOut).toEqual(['s2']))
  })

  it('shows the wrong current password on the field', async () => {
    serve()
    server.use(
      http.post('/api/me/password', () =>
        HttpResponse.json({ error: { code: 'wrong_password', message: 'wrong' } }, { status: 422 }),
      ),
    )
    const { user } = renderPage()
    await user.click(await screen.findByRole('button', { name: en['settings.changePassword'] }))
    const dialog = await screen.findByRole('dialog')
    await user.type(within(dialog).getByLabelText(en['settings.currentPassword']), 'not my password')
    await user.type(within(dialog).getByLabelText(en['settings.newPassword']), 'a brand new password')
    await user.click(within(dialog).getByRole('button', { name: en['settings.changePassword'] }))
    expect(await within(dialog).findByText(en['settings.error.wrongPassword'])).toBeInTheDocument()
  })

  it('lists what blocks deleting the account', async () => {
    serve()
    server.use(
      http.delete('/api/me', () =>
        HttpResponse.json(
          { error: { code: 'account_has_obligations', message: 'busy', fields: { listings: '1', leadingBids: '2', deals: '0' } } },
          { status: 409 },
        ),
      ),
    )
    const onDeleted = vi.fn()
    const { user } = renderPage(onDeleted)
    await user.click(await screen.findByRole('button', { name: en['settings.deleteAccount'] }))
    const dialog = await screen.findByRole('dialog')
    await user.type(within(dialog).getByLabelText(en['auth.password']), 'correct horse battery')
    await user.click(within(dialog).getByRole('button', { name: en['settings.delete.confirm'] }))

    const alert = await within(dialog).findByRole('alert')
    expect(alert).toHaveTextContent('1 listing in review or on auction')
    expect(alert).toHaveTextContent('2 leading bids on running auctions')
    expect(alert).not.toHaveTextContent('deal in progress')
    expect(onDeleted).not.toHaveBeenCalled()
  })

  it('leaves the page once the account is deleted', async () => {
    serve()
    server.use(http.delete('/api/me', () => new HttpResponse(null, { status: 204 })))
    const onDeleted = vi.fn()
    const { user } = renderPage(onDeleted)
    await user.click(await screen.findByRole('button', { name: en['settings.deleteAccount'] }))
    const dialog = await screen.findByRole('dialog')
    await user.type(within(dialog).getByLabelText(en['auth.password']), 'correct horse battery')
    await user.click(within(dialog).getByRole('button', { name: en['settings.delete.confirm'] }))
    await waitFor(() => expect(onDeleted).toHaveBeenCalled())
  })
})
