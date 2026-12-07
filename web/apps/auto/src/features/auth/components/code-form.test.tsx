import { describe, expect, it, vi } from 'vitest'
import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { CodeForm } from '@/features/auth/components/code-form'
import en from '@/locales/en.json'

// What RTK Query's .unwrap() throws for an error answer.
const apiError = (status: number, code: string) => ({ status, data: { error: { code, message: code } } })

function renderCodeForm(props: Partial<Parameters<typeof CodeForm>[0]> = {}) {
  const handlers = {
    verify: vi.fn().mockResolvedValue(undefined),
    resend: vi.fn().mockResolvedValue(undefined),
    onVerified: vi.fn(),
  }
  render(<CodeForm title="Confirm your phone" subtitle="Code sent" label="SMS code" {...handlers} {...props} />)
  return { user: userEvent.setup(), ...handlers, ...props }
}

describe('CodeForm', () => {
  it('verifies the 6 digits and calls onVerified', async () => {
    const { user, verify, onVerified } = renderCodeForm()

    await user.type(screen.getByLabelText('SMS code'), '123456')
    await user.click(screen.getByRole('button', { name: en['code.submit'] }))

    await vi.waitFor(() => expect(onVerified).toHaveBeenCalledOnce())
    expect(verify).toHaveBeenCalledWith('123456')
  })

  it('asks for 6 digits before calling the API', async () => {
    const { user, verify } = renderCodeForm()

    await user.type(screen.getByLabelText('SMS code'), '12a4')
    await user.click(screen.getByRole('button', { name: en['code.submit'] }))

    expect(await screen.findByRole('alert')).toHaveTextContent(en['code.error.format'])
    expect(verify).not.toHaveBeenCalled()
  })

  const serverErrors = [
    { name: 'wrong or expired code (422 invalid_code)', error: apiError(422, 'invalid_code'), want: en['code.error.invalid'] },
    { name: 'too many tries (429)', error: apiError(429, 'rate_limited'), want: en['auth.error.rateLimited'] },
    { name: 'network failure', error: { status: 'FETCH_ERROR', error: 'offline' }, want: en['auth.error.generic'] },
  ]

  it.each(serverErrors)('shows the error for a $name', async ({ error, want }) => {
    const { user, onVerified } = renderCodeForm({ verify: vi.fn().mockRejectedValue(error) })

    await user.type(screen.getByLabelText('SMS code'), '123456')
    await user.click(screen.getByRole('button', { name: en['code.submit'] }))

    expect(await screen.findByRole('alert')).toHaveTextContent(want)
    expect(onVerified).not.toHaveBeenCalled()
  })

  it('hides "Resend" until the countdown ends', () => {
    renderCodeForm({ resendAfter: 45 })

    expect(screen.getByText(en['code.resendIn'], { exact: false })).toHaveTextContent('0:45')
    expect(screen.queryByRole('button', { name: en['code.resend'] })).not.toBeInTheDocument()
  })

  it('resends the code when the countdown is over', async () => {
    const resend = vi.fn().mockResolvedValue(undefined)
    const { user } = renderCodeForm({ resendAfter: 0, resend })

    await user.click(screen.getByRole('button', { name: en['code.resend'] }))

    expect(resend).toHaveBeenCalledOnce()
  })

  it('shows the error when resending is rate limited (3 SMS a day)', async () => {
    const { user } = renderCodeForm({ resendAfter: 0, resend: vi.fn().mockRejectedValue(apiError(429, 'rate_limited')) })

    await user.click(screen.getByRole('button', { name: en['code.resend'] }))

    expect(await screen.findByRole('alert')).toHaveTextContent(en['auth.error.rateLimited'])
  })
})
