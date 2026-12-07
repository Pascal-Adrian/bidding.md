// Tests the Button primitive from packages/ui through the same import path the app
// uses; packages/ui has no test tooling of its own.
import { describe, expect, it, vi } from 'vitest'
import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { Button } from '@bidding/ui/components/button'

describe('Button', () => {
  const variants = [
    { variant: 'default', wantClass: 'bg-accent' },
    { variant: 'destructive', wantClass: 'bg-error' },
    { variant: 'outline', wantClass: 'border-line-strong' },
    { variant: 'secondary', wantClass: 'bg-surface' },
    { variant: 'ghost', wantClass: 'hover:bg-surface' },
    { variant: 'link', wantClass: 'text-accent' },
  ] as const

  it.each(variants)('renders the $variant variant', ({ variant, wantClass }) => {
    render(<Button variant={variant}>Bid</Button>)

    const button = screen.getByRole('button', { name: 'Bid' })
    expect(button).toHaveAttribute('data-variant', variant)
    expect(button).toHaveClass(wantClass, 'rounded-xl')
  })

  // docs/design.md: touch targets ≥ 44 px (h-11), form buttons 52 px (h-13).
  const sizes = [
    { size: 'default', wantClass: 'h-11' },
    { size: 'form', wantClass: 'h-13' },
    { size: 'icon', wantClass: 'size-11' },
  ] as const

  it.each(sizes)('renders the $size size', ({ size, wantClass }) => {
    render(<Button size={size}>Bid</Button>)

    const button = screen.getByRole('button', { name: 'Bid' })
    expect(button).toHaveAttribute('data-size', size)
    expect(button).toHaveClass(wantClass)
  })

  it('lets className override variant classes (tailwind-merge)', () => {
    render(<Button className="bg-ink">Bid</Button>)

    const button = screen.getByRole('button', { name: 'Bid' })
    expect(button).toHaveClass('bg-ink')
    expect(button).not.toHaveClass('bg-accent')
  })

  it('renders its child element with asChild', () => {
    render(
      <Button asChild>
        <a href="/sell">Sell a car</a>
      </Button>,
    )

    const link = screen.getByRole('link', { name: 'Sell a car' })
    expect(link).toHaveAttribute('href', '/sell')
    expect(link).toHaveAttribute('data-slot', 'button')
    expect(screen.queryByRole('button')).not.toBeInTheDocument()
  })

  it('calls onClick, but not when disabled', async () => {
    const user = userEvent.setup()
    const onClick = vi.fn()
    const { rerender } = render(<Button onClick={onClick}>Bid</Button>)

    await user.click(screen.getByRole('button', { name: 'Bid' }))
    expect(onClick).toHaveBeenCalledTimes(1)

    rerender(
      <Button onClick={onClick} disabled>
        Bid
      </Button>,
    )
    await user.click(screen.getByRole('button', { name: 'Bid' }))
    expect(onClick).toHaveBeenCalledTimes(1)
  })
})
