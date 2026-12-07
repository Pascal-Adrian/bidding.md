import { http, HttpResponse } from 'msw'
import { describe, expect, it, vi } from 'vitest'
import { screen } from '@testing-library/react'
import { createMemoryRouter, RouterProvider } from 'react-router'
import { ResetFlow } from '@/features/auth/components/reset-flow'
import type { PasswordResetCodeRequest, ResetPasswordRequest } from '@/features/auth/types/user'
import { server } from '@/testing/mocks/server'
import { renderWithProviders } from '@/testing/test-utils'
import en from '@/locales/en.json'

function renderFlow() {
  const router = createMemoryRouter([{ path: '/reset-password', element: <ResetFlow /> }], {
    initialEntries: ['/reset-password'],
  })
  return renderWithProviders(<RouterProvider router={router} />)
}

describe('ResetFlow', () => {
  it('goes from the email to a changed password and links to log in', async () => {
    let requested: PasswordResetCodeRequest | undefined
    let reset: ResetPasswordRequest | undefined
    server.use(
      http.post('/api/auth/password-reset/send', async ({ request }) => {
        requested = (await request.json()) as PasswordResetCodeRequest
        return new HttpResponse(null, { status: 204 })
      }),
      http.post('/api/auth/password-reset', async ({ request }) => {
        reset = (await request.json()) as ResetPasswordRequest
        return new HttpResponse(null, { status: 204 })
      }),
    )
    const { user } = renderFlow()

    await user.type(screen.getByLabelText(en['auth.email']), ' ana@example.md ')
    await user.click(screen.getByRole('button', { name: en['reset.request.submit'] }))

    expect(await screen.findByText('ana@example.md')).toBeInTheDocument()
    await user.type(screen.getByLabelText(en['reset.new.code']), '123456')
    await user.type(screen.getByLabelText(en['reset.new.password']), 'a brand new passphrase')
    await user.click(screen.getByRole('button', { name: en['reset.new.submit'] }))

    expect(await screen.findByRole('heading', { name: en['reset.done.title'] })).toBeInTheDocument()
    expect(screen.getByRole('link', { name: en['reset.done.cta'] })).toHaveAttribute('href', '/login')
    expect(requested).toEqual({ email: 'ana@example.md' })
    expect(reset).toEqual({ email: 'ana@example.md', code: '123456', password: 'a brand new passphrase' })
  })

  it('checks the email before calling the API', async () => {
    const send = vi.fn()
    server.use(http.post('/api/auth/password-reset/send', send))
    const { user } = renderFlow()

    await user.type(screen.getByLabelText(en['auth.email']), 'ana@')
    await user.click(screen.getByRole('button', { name: en['reset.request.submit'] }))

    expect(await screen.findByRole('alert')).toHaveTextContent(en['register.error.emailInvalid'])
    expect(send).not.toHaveBeenCalled()
  })

  it('"Use another email" goes back with the email filled in', async () => {
    server.use(http.post('/api/auth/password-reset/send', () => new HttpResponse(null, { status: 204 })))
    const { user } = renderFlow()

    await user.type(screen.getByLabelText(en['auth.email']), 'ana@example.md')
    await user.click(screen.getByRole('button', { name: en['reset.request.submit'] }))
    await user.click(await screen.findByRole('button', { name: en['reset.otherEmail'] }))

    expect(await screen.findByLabelText(en['auth.email'])).toHaveValue('ana@example.md')
  })
})
