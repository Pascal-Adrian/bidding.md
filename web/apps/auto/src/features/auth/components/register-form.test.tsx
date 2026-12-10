import { http, HttpResponse } from 'msw'
import { describe, expect, it, vi } from 'vitest'
import { screen } from '@testing-library/react'
import { createMemoryRouter, RouterProvider } from 'react-router'
import { RegisterForm } from '@/features/auth/components/register-form'
import type { ApiErrorResponse, RegisterRequest, User } from '@/features/auth/types/user'
import { server } from '@/testing/mocks/server'
import { renderWithProviders } from '@/testing/test-utils'
import en from '@/locales/en.json'

const newUser: User = {
  id: '5d1c2f3a-8b7e-4f6d-9c0a-1b2c3d4e5f60',
  email: 'ana@example.md',
  role: 'user',
  emailVerified: false,
  phoneVerified: false,
  createdAt: '2026-12-07T09:00:00Z',
  displayName: '',
  city: '',
}

function renderForm() {
  const onRegistered = vi.fn()
  const router = createMemoryRouter(
    [{ path: '/register', element: <RegisterForm eyebrow="Step 1 of 3" onRegistered={onRegistered} /> }],
    { initialEntries: ['/register'] },
  )
  return { onRegistered, ...renderWithProviders(<RouterProvider router={router} />) }
}

type Fill = { email?: string; password?: string; terms?: boolean }

async function fillAndSubmit(user: ReturnType<typeof renderForm>['user'], fill: Fill) {
  const { email = 'ana@example.md', password = 'twelve chars', terms = true } = fill
  if (email) await user.type(screen.getByLabelText(en['auth.email']), email)
  if (password) await user.type(screen.getByLabelText(en['auth.password']), password)
  if (terms) await user.click(screen.getByRole('checkbox'))
  await user.click(screen.getByRole('button', { name: en['register.submit'] }))
}

describe('RegisterForm', () => {
  it('creates the account with email and password only', async () => {
    let sent: RegisterRequest | undefined
    server.use(
      http.post('/api/auth/register', async ({ request }) => {
        sent = (await request.json()) as RegisterRequest
        return HttpResponse.json(newUser, { status: 201 })
      }),
    )
    const { user, onRegistered } = renderForm()

    await fillAndSubmit(user, { email: ' ana@example.md ' })

    await vi.waitFor(() => expect(onRegistered).toHaveBeenCalledOnce())
    expect(sent).toEqual({ email: 'ana@example.md', password: 'twelve chars' })
  })

  const invalid = [
    { name: 'not an email', fill: { email: 'ana@' }, want: en['register.error.emailInvalid'] },
    { name: 'password of 11 characters', fill: { password: 'eleven char' }, want: en['register.error.passwordTooShort'] },
    // 11 emoji are 22 UTF-16 units but 11 characters for the backend.
    { name: 'password of 11 emoji', fill: { password: '🚗'.repeat(11) }, want: en['register.error.passwordTooShort'] },
    { name: 'terms not accepted', fill: { terms: false }, want: en['register.error.termsRequired'] },
  ]

  it.each(invalid)('rejects $name without calling the API', async ({ fill, want }) => {
    const registerHandler = vi.fn()
    server.use(http.post('/api/auth/register', registerHandler))
    const { user } = renderForm()

    await fillAndSubmit(user, fill)

    expect(await screen.findByRole('alert')).toHaveTextContent(want)
    expect(registerHandler).not.toHaveBeenCalled()
  })

  it('says so when the email already has an account (409 email_taken)', async () => {
    server.use(
      http.post('/api/auth/register', () =>
        HttpResponse.json<ApiErrorResponse>({ error: { code: 'email_taken', message: 'taken' } }, { status: 409 }),
      ),
    )
    const { user, onRegistered } = renderForm()

    await fillAndSubmit(user, {})

    expect(await screen.findByRole('alert')).toHaveTextContent(en['register.error.emailTaken'])
    expect(onRegistered).not.toHaveBeenCalled()
  })
})
