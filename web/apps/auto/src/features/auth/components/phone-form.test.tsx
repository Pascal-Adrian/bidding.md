import { http, HttpResponse } from 'msw'
import { describe, expect, it, vi } from 'vitest'
import { screen } from '@testing-library/react'
import { PhoneForm } from '@/features/auth/components/phone-form'
import type { ApiErrorResponse, PhoneRequest } from '@/features/auth/types/user'
import { server } from '@/testing/mocks/server'
import { renderWithProviders } from '@/testing/test-utils'
import en from '@/locales/en.json'

describe('PhoneForm', () => {
  const valid = [
    { name: 'spaced national number', typed: '69 123 456' },
    { name: 'leading 0', typed: '069123456' },
    { name: 'dashes and dots', typed: '69-123.456' },
    { name: 'number starting with 7', typed: '78123456', want: '+37378123456' },
  ]

  it.each(valid)('sends +373 and the number for a $name', async ({ typed, want = '+37369123456' }) => {
    let sent: PhoneRequest | undefined
    server.use(
      http.post('/api/auth/verify-phone/send', async ({ request }) => {
        sent = (await request.json()) as PhoneRequest
        return new HttpResponse(null, { status: 204 })
      }),
    )
    const onSent = vi.fn()
    const { user } = renderWithProviders(<PhoneForm onSent={onSent} />)

    await user.type(screen.getByLabelText(en['phone.label']), typed)
    await user.click(screen.getByRole('button', { name: en['phone.submit'] }))

    await vi.waitFor(() => expect(onSent).toHaveBeenCalledWith(want))
    expect(sent).toEqual({ phone: want })
  })

  const invalid = [
    { name: 'too short', typed: '6912345' },
    { name: 'landline (starts with 2)', typed: '22123456' },
    { name: 'letters', typed: '69abc456' },
  ]

  it.each(invalid)('rejects a number that is $name without calling the API', async ({ typed }) => {
    const send = vi.fn()
    server.use(http.post('/api/auth/verify-phone/send', send))
    const { user } = renderWithProviders(<PhoneForm onSent={vi.fn()} />)

    await user.type(screen.getByLabelText(en['phone.label']), typed)
    await user.click(screen.getByRole('button', { name: en['phone.submit'] }))

    expect(await screen.findByRole('alert')).toHaveTextContent(en['phone.error.format'])
    expect(send).not.toHaveBeenCalled()
  })

  it('says so when the number belongs to another account (409 phone_taken)', async () => {
    server.use(
      http.post('/api/auth/verify-phone/send', () =>
        HttpResponse.json<ApiErrorResponse>({ error: { code: 'phone_taken', message: 'taken' } }, { status: 409 }),
      ),
    )
    const onSent = vi.fn()
    const { user } = renderWithProviders(<PhoneForm onSent={onSent} />)

    await user.type(screen.getByLabelText(en['phone.label']), '69123456')
    await user.click(screen.getByRole('button', { name: en['phone.submit'] }))

    expect(await screen.findByRole('alert')).toHaveTextContent(en['phone.error.taken'])
    expect(onSent).not.toHaveBeenCalled()
  })
})
