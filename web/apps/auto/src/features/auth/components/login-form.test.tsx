import { http, HttpResponse } from 'msw'
import { describe, expect, it, vi } from 'vitest'
import { screen } from '@testing-library/react'
import { createMemoryRouter, RouterProvider } from 'react-router'
import { LoginForm } from '@/features/auth/components/login-form'
import type { ApiErrorResponse, LoginRequest, User } from '@/features/auth/types/user'
import { server } from '@/testing/mocks/server'
import { renderWithProviders } from '@/testing/test-utils'
import en from '@/locales/en.json'

const user: User = {
  id: '0b9f6c1e-6f5a-4c3e-9a51-2d7e8f1a0c11',
  email: 'ion@example.md',
  role: 'user',
  emailVerified: true,
  phoneVerified: true,
  phone: '+37369123456',
  createdAt: '2026-12-01T10:00:00Z',
  displayName: '',
  city: '',
}

function renderLoginForm() {
  const onSuccess = vi.fn()
  const router = createMemoryRouter([{ path: '/login', element: <LoginForm onSuccess={onSuccess} /> }], {
    initialEntries: ['/login'],
  })
  return { onSuccess, ...renderWithProviders(<RouterProvider router={router} />) }
}

function errorResponse(status: number, code: ApiErrorResponse['error']['code']) {
  return () => HttpResponse.json<ApiErrorResponse>({ error: { code, message: code } }, { status })
}

describe('LoginForm', () => {
  it('logs in, fills the getMe cache and calls onSuccess', async () => {
    let sent: LoginRequest | undefined
    server.use(
      http.post('/api/auth/login', async ({ request }) => {
        sent = (await request.json()) as LoginRequest
        return HttpResponse.json(user)
      }),
    )
    const { user: ue, onSuccess, store } = renderLoginForm()

    await ue.type(screen.getByLabelText(en['auth.email']), '  ion@example.md ')
    await ue.type(screen.getByLabelText(en['auth.password']), 'correct horse battery')
    await ue.click(screen.getByRole('button', { name: en['login.submit'] }))

    await vi.waitFor(() => expect(onSuccess).toHaveBeenCalledOnce())
    expect(sent).toEqual({ email: 'ion@example.md', password: 'correct horse battery' })
    expect(store.getState().api.queries['getMe(undefined)']?.data).toEqual(user)
  })

  it('shows a required-field error and sends nothing when the form is empty', async () => {
    const login = vi.fn()
    server.use(http.post('/api/auth/login', login))
    const { user: ue } = renderLoginForm()

    await ue.click(screen.getByRole('button', { name: en['login.submit'] }))

    expect(await screen.findByRole('alert')).toHaveTextContent(en['auth.error.emailRequired'])
    expect(screen.getByLabelText(en['auth.email'])).toBeInvalid()
    expect(login).not.toHaveBeenCalled()
  })

  const serverErrors = [
    { name: 'wrong email or password (401)', response: errorResponse(401, 'invalid_credentials'), want: en['login.error.invalidCredentials'] },
    { name: 'rate limited (429)', response: errorResponse(429, 'rate_limited'), want: en['auth.error.rateLimited'] },
    { name: 'server error (500)', response: errorResponse(500, 'internal'), want: en['auth.error.generic'] },
  ]

  it.each(serverErrors)('shows the error when $name', async ({ response, want }) => {
    server.use(http.post('/api/auth/login', response))
    const { user: ue, onSuccess } = renderLoginForm()

    await ue.type(screen.getByLabelText(en['auth.email']), 'ion@example.md')
    await ue.type(screen.getByLabelText(en['auth.password']), 'wrong password')
    await ue.click(screen.getByRole('button', { name: en['login.submit'] }))

    expect(await screen.findByRole('alert')).toHaveTextContent(want)
    expect(onSuccess).not.toHaveBeenCalled()
  })

  it('toggles the password between hidden and shown', async () => {
    const { user: ue } = renderLoginForm()
    const password = screen.getByLabelText(en['auth.password'])

    expect(password).toHaveAttribute('type', 'password')
    await ue.click(screen.getByRole('button', { name: en['auth.showPassword'] }))
    expect(password).toHaveAttribute('type', 'text')
    await ue.click(screen.getByRole('button', { name: en['auth.hidePassword'] }))
    expect(password).toHaveAttribute('type', 'password')
  })
})
