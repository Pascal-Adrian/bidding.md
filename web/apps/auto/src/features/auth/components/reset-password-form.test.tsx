import { http, HttpResponse } from 'msw'
import { describe, expect, it, vi } from 'vitest'
import { screen } from '@testing-library/react'
import { useGetMeQuery } from '@/features/auth/api/auth-api'
import { ResetPasswordForm } from '@/features/auth/components/reset-password-form'
import type { ApiErrorResponse, User } from '@/features/auth/types/user'
import { server } from '@/testing/mocks/server'
import { renderWithProviders } from '@/testing/test-utils'
import en from '@/locales/en.json'

function renderForm(props: { resendAfter?: number } = {}) {
  const onReset = vi.fn()
  return { onReset, ...renderWithProviders(<ResetPasswordForm email="ana@example.md" onReset={onReset} onChangeEmail={vi.fn()} {...props} />) }
}

async function fillAndSubmit(user: ReturnType<typeof renderForm>['user'], code: string, password: string) {
  if (code) await user.type(screen.getByLabelText(en['reset.new.code']), code)
  if (password) await user.type(screen.getByLabelText(en['reset.new.password']), password)
  await user.click(screen.getByRole('button', { name: en['reset.new.submit'] }))
}

describe('ResetPasswordForm', () => {
  const invalid = [
    { name: 'code not 6 digits', code: '12a4', password: 'a brand new passphrase', want: en['code.error.format'] },
    { name: 'password of 11 characters', code: '123456', password: 'eleven char', want: en['register.error.passwordTooShort'] },
  ]

  it.each(invalid)('rejects a $name without calling the API', async ({ code, password, want }) => {
    const reset = vi.fn()
    server.use(http.post('/api/auth/password-reset', reset))
    const { user } = renderForm()

    await fillAndSubmit(user, code, password)

    expect(await screen.findByRole('alert')).toHaveTextContent(want)
    expect(reset).not.toHaveBeenCalled()
  })

  it('says the code is wrong or expired (422 invalid_code)', async () => {
    server.use(
      http.post('/api/auth/password-reset', () =>
        HttpResponse.json<ApiErrorResponse>({ error: { code: 'invalid_code', message: 'x' } }, { status: 422 }),
      ),
    )
    const { user, onReset } = renderForm()

    await fillAndSubmit(user, '000000', 'a brand new passphrase')

    expect(await screen.findByRole('alert')).toHaveTextContent(en['code.error.invalid'])
    expect(onReset).not.toHaveBeenCalled()
  })

  it('drops the cached user after a reset, since every session was ended', async () => {
    const cachedUser: User = {
      id: 'u1',
      email: 'ana@example.md',
      role: 'user',
      emailVerified: true,
      phoneVerified: true,
      createdAt: '2026-12-01T10:00:00Z',
      displayName: '',
      city: '',
    }
    let sessionEnded = false
    server.use(
      http.get('/api/auth/me', () =>
        sessionEnded
          ? HttpResponse.json<ApiErrorResponse>({ error: { code: 'unauthenticated', message: 'x' } }, { status: 401 })
          : HttpResponse.json(cachedUser),
      ),
      http.post('/api/auth/password-reset', () => {
        sessionEnded = true
        return new HttpResponse(null, { status: 204 })
      }),
    )
    // MeProbe stands in for any part of the app that shows the logged-in user.
    function MeProbe() {
      const { data } = useGetMeQuery()
      return <p data-testid="me">{data?.email ?? 'logged out'}</p>
    }
    const onReset = vi.fn()
    const { user } = renderWithProviders(
      <>
        <MeProbe />
        <ResetPasswordForm email="ana@example.md" onReset={onReset} onChangeEmail={vi.fn()} />
      </>,
    )
    await vi.waitFor(() => expect(screen.getByTestId('me')).toHaveTextContent('ana@example.md'))

    await fillAndSubmit(user, '123456', 'a brand new passphrase')

    await vi.waitFor(() => expect(onReset).toHaveBeenCalledOnce())
    await vi.waitFor(() => expect(screen.getByTestId('me')).toHaveTextContent('logged out'))
  })

  it('resends the code to the same email', async () => {
    const send = vi.fn(() => new HttpResponse(null, { status: 204 }))
    server.use(http.post('/api/auth/password-reset/send', send))
    const { user } = renderForm({ resendAfter: 0 })

    await user.click(screen.getByRole('button', { name: en['code.resend'] }))

    await vi.waitFor(() => expect(send).toHaveBeenCalledOnce())
  })
})
