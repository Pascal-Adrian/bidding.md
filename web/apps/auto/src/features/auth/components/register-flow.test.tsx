import { http, HttpResponse } from 'msw'
import { describe, expect, it } from 'vitest'
import { screen } from '@testing-library/react'
import { createMemoryRouter, RouterProvider } from 'react-router'
import { RegisterFlow } from '@/features/auth/components/register-flow'
import type { User } from '@/features/auth/types/user'
import { server } from '@/testing/mocks/server'
import { renderWithProviders } from '@/testing/test-utils'
import en from '@/locales/en.json'

const base: User = {
  id: '5d1c2f3a-8b7e-4f6d-9c0a-1b2c3d4e5f60',
  email: 'ana@example.md',
  role: 'user',
  emailVerified: false,
  phoneVerified: false,
  createdAt: '2026-12-07T09:00:00Z',
  displayName: '',
  city: '',
}

function renderFlow() {
  const router = createMemoryRouter([{ path: '/register', element: <RegisterFlow /> }], {
    initialEntries: ['/register'],
  })
  return renderWithProviders(<RouterProvider router={router} />)
}

describe('RegisterFlow', () => {
  it('goes from the account to a confirmed phone and email', async () => {
    server.use(
      http.post('/api/auth/register', () => HttpResponse.json(base, { status: 201 })),
      http.post('/api/auth/verify-phone/send', () => new HttpResponse(null, { status: 204 })),
      http.post('/api/auth/verify-phone', () =>
        HttpResponse.json({ ...base, phone: '+37369123456', phoneVerified: true }),
      ),
      http.post('/api/auth/verify-email', () =>
        HttpResponse.json({ ...base, phone: '+37369123456', phoneVerified: true, emailVerified: true }),
      ),
    )
    const { user } = renderFlow()

    await user.type(await screen.findByLabelText(en['auth.email']), 'ana@example.md')
    await user.type(screen.getByLabelText(en['auth.password']), 'twelve chars')
    await user.click(screen.getByRole('checkbox'))
    await user.click(screen.getByRole('button', { name: en['register.submit'] }))

    await user.type(await screen.findByLabelText(en['phone.label']), '69 123 456')
    await user.click(screen.getByRole('button', { name: en['phone.submit'] }))

    expect(await screen.findByText('+373 69 ••• 456')).toBeInTheDocument()
    await user.type(screen.getByLabelText(en['register.phoneCode.label']), '123456')
    await user.click(screen.getByRole('button', { name: en['code.submit'] }))

    expect(await screen.findByText('ana@example.md')).toBeInTheDocument()
    await user.type(screen.getByLabelText(en['register.email.label']), '654321')
    await user.click(screen.getByRole('button', { name: en['code.submit'] }))

    expect(await screen.findByRole('heading', { name: en['register.done.title'] })).toBeInTheDocument()
    expect(screen.getByRole('link', { name: en['register.done.cta'] })).toHaveAttribute('href', '/')
  })

  it('"Change number" goes back to the phone field with the number filled in', async () => {
    server.use(
      http.get('/api/auth/me', () => HttpResponse.json(base)),
      http.post('/api/auth/verify-phone/send', () => new HttpResponse(null, { status: 204 })),
    )
    const { user } = renderFlow()

    await user.type(await screen.findByLabelText(en['phone.label']), '69123456')
    await user.click(screen.getByRole('button', { name: en['phone.submit'] }))
    await user.click(await screen.findByRole('button', { name: en['register.changeNumber'] }))

    expect(await screen.findByLabelText(en['phone.label'])).toHaveValue('69123456')
  })

  it('starts at the email step for a logged-in user with a confirmed phone', async () => {
    server.use(http.get('/api/auth/me', () => HttpResponse.json({ ...base, phoneVerified: true })))

    renderFlow()

    expect(await screen.findByRole('heading', { name: en['register.email.title'] })).toBeInTheDocument()
    expect(screen.getByText(en['register.step.email'])).toBeInTheDocument()
  })
})
