// Tests the Input and Label primitives from packages/ui through the same import
// paths the app uses; packages/ui has no test tooling of its own.
import { describe, expect, it } from 'vitest'
import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { Input } from '@bidding/ui/components/input'
import { Label } from '@bidding/ui/components/label'

describe('Input and Label', () => {
  it('focuses the input when its label is clicked', async () => {
    const user = userEvent.setup()
    render(
      <>
        <Label htmlFor="email">Email</Label>
        <Input id="email" type="email" />
      </>,
    )

    await user.click(screen.getByText('Email'))

    expect(screen.getByLabelText('Email')).toHaveFocus()
  })

  it('uses the form size from docs/design.md and the error border when invalid', () => {
    render(<Input aria-label="Password" aria-invalid />)

    const input = screen.getByLabelText('Password')
    expect(input).toHaveClass('h-12.5', 'text-base', 'rounded-xl', 'aria-invalid:border-error')
    expect(input).toBeInvalid()
  })
})
