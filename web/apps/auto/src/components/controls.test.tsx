// Tests the Tabs, Switch and Skeleton primitives from packages/ui through the app's import paths.
import { describe, expect, it, vi } from 'vitest'
import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { Tabs, TabsContent, TabsList, TabsTrigger } from '@bidding/ui/components/tabs'
import { Switch } from '@bidding/ui/components/switch'
import { Skeleton } from '@bidding/ui/components/skeleton'

describe('Tabs', () => {
  it.each(['line', 'default'] as const)('switches panels (%s variant)', async (variant) => {
    const user = userEvent.setup()
    render(
      <Tabs defaultValue="live">
        <TabsList variant={variant} aria-label="List">
          <TabsTrigger value="live">Live now</TabsTrigger>
          <TabsTrigger value="results">Results</TabsTrigger>
        </TabsList>
        <TabsContent value="live">Live list</TabsContent>
        <TabsContent value="results">Results list</TabsContent>
      </Tabs>,
    )

    expect(screen.getByRole('tablist')).toHaveAttribute('data-variant', variant)
    expect(screen.getByRole('tab', { name: 'Live now' })).toHaveAttribute('aria-selected', 'true')
    expect(screen.getByRole('tabpanel')).toHaveTextContent('Live list')

    await user.click(screen.getByRole('tab', { name: 'Results' }))
    expect(screen.getByRole('tab', { name: 'Results' })).toHaveAttribute('aria-selected', 'true')
    expect(screen.getByRole('tabpanel')).toHaveTextContent('Results list')
  })
})

describe('Switch', () => {
  it('is a 52 × 44 switch that toggles', async () => {
    const user = userEvent.setup()
    const onChange = vi.fn()
    render(<Switch aria-label="No reserve only" onCheckedChange={onChange} />)

    const toggle = screen.getByRole('switch', { name: 'No reserve only' })
    expect(toggle).toHaveClass('h-11', 'w-13')
    expect(toggle).toHaveAttribute('aria-checked', 'false')

    await user.click(toggle)
    expect(toggle).toHaveAttribute('aria-checked', 'true')
    expect(onChange).toHaveBeenCalledWith(true)
  })
})

describe('Skeleton', () => {
  it('is hidden from assistive technology', () => {
    const { container } = render(<Skeleton className="h-56 rounded-xl" />)
    expect(container.firstChild).toHaveAttribute('aria-hidden')
    expect(container.firstChild).toHaveClass('bg-placeholder', 'h-56', 'rounded-xl')
  })
})
