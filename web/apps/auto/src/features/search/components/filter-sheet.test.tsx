import { describe, expect, it, vi } from 'vitest'
import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import en from '@/locales/en.json'
import { FilterSheet } from '@/features/search/components/filter-sheet'
import { emptyFilters } from '@/features/search/utils/filters'

function renderSheet(onApply = vi.fn(), onOpenChange = vi.fn()) {
  render(<FilterSheet open onOpenChange={onOpenChange} filters={emptyFilters} onApply={onApply} />)
  return { user: userEvent.setup(), onApply, onOpenChange }
}

describe('FilterSheet', () => {
  it('collects chips, fields and the toggle, then applies them', async () => {
    const { user, onApply, onOpenChange } = renderSheet()

    await user.click(screen.getByRole('button', { name: 'BMW' }))
    await user.click(screen.getByRole('button', { name: en['vehicle.fuel.diesel'] }))
    await user.click(screen.getByRole('button', { name: en['vehicle.gearbox.automatic'] }))
    await user.type(screen.getByRole('textbox', { name: en['filters.priceMax'] }), '20,000')
    await user.click(screen.getByRole('switch', { name: en['filters.noReserve'] }))

    expect(screen.getByRole('button', { name: en['vehicle.fuel.diesel'] })).toHaveAttribute('aria-pressed', 'true')
    await user.click(screen.getByRole('button', { name: 'Show results · 5 filters' }))

    expect(onApply).toHaveBeenCalledWith({
      ...emptyFilters,
      make: 'BMW',
      fuel: ['diesel'],
      gearbox: ['automatic'],
      priceMax: 20000,
      noReserve: true,
    })
    expect(onOpenChange).toHaveBeenCalledWith(false)
  })

  it('picks one make at a time', async () => {
    const { user } = renderSheet()

    await user.click(screen.getByRole('button', { name: 'BMW' }))
    await user.click(screen.getByRole('button', { name: 'Dacia' }))

    expect(screen.getByRole('button', { name: 'BMW' })).toHaveAttribute('aria-pressed', 'false')
    expect(screen.getByRole('button', { name: 'Dacia' })).toHaveAttribute('aria-pressed', 'true')
  })

  it('resets the draft', async () => {
    const { user } = renderSheet()

    await user.click(screen.getByRole('button', { name: en['vehicle.drivetrain.awd'] }))
    expect(screen.getByRole('button', { name: 'Show results · 1 filters' })).toBeInTheDocument()

    await user.click(screen.getByRole('button', { name: en['filters.reset'] }))
    expect(screen.getByRole('button', { name: en['filters.showResults'] })).toBeInTheDocument()
    expect(screen.getByRole('button', { name: en['vehicle.drivetrain.awd'] })).toHaveAttribute('aria-pressed', 'false')
  })
})
