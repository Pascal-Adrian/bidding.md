// Tests the Sheet and Dialog primitives from packages/ui (both are Radix Dialogs) through the
// import paths the app uses; packages/ui has no test tooling of its own.
import { describe, expect, it } from 'vitest'
import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { Sheet, SheetContent, SheetDescription, SheetTitle, SheetTrigger } from '@bidding/ui/components/sheet'
import { Dialog, DialogContent, DialogDescription, DialogTitle, DialogTrigger } from '@bidding/ui/components/dialog'

describe('Sheet', () => {
  function renderSheet(closeLabel?: string) {
    render(
      <Sheet>
        <SheetTrigger>Open</SheetTrigger>
        <SheetContent closeLabel={closeLabel}>
          <SheetTitle>Filters</SheetTitle>
          <SheetDescription>Pick filters</SheetDescription>
        </SheetContent>
      </Sheet>,
    )
    return userEvent.setup()
  }

  it('opens as a bottom sheet with the design overlay and radius', async () => {
    const user = renderSheet()
    await user.click(screen.getByRole('button', { name: 'Open' }))

    const sheet = screen.getByRole('dialog', { name: 'Filters' })
    expect(sheet).toHaveAttribute('data-side', 'bottom')
    expect(sheet).toHaveClass('bottom-0', 'rounded-t-[18px]')
    expect(document.querySelector('[data-slot="sheet-overlay"]')).toHaveClass('bg-ink/55')
  })

  it('has a close button only when given a label, and closes on Escape', async () => {
    const user = renderSheet('Close filters')
    await user.click(screen.getByRole('button', { name: 'Open' }))

    await user.click(screen.getByRole('button', { name: 'Close filters' }))
    expect(screen.queryByRole('dialog')).not.toBeInTheDocument()

    await user.click(screen.getByRole('button', { name: 'Open' }))
    await user.keyboard('{Escape}')
    expect(screen.queryByRole('dialog')).not.toBeInTheDocument()
  })

  it('has no close button without a label', async () => {
    const user = renderSheet()
    await user.click(screen.getByRole('button', { name: 'Open' }))
    expect(screen.queryByRole('button', { name: /close/i })).not.toBeInTheDocument()
  })
})

describe('Dialog', () => {
  it('opens centred with a title, description and close button', async () => {
    const user = userEvent.setup()
    render(
      <Dialog>
        <DialogTrigger>Delete account</DialogTrigger>
        <DialogContent closeLabel="Close">
          <DialogTitle>Delete your account?</DialogTitle>
          <DialogDescription>This can’t be undone.</DialogDescription>
        </DialogContent>
      </Dialog>,
    )

    await user.click(screen.getByRole('button', { name: 'Delete account' }))
    const dialog = screen.getByRole('dialog', { name: 'Delete your account?' })
    expect(dialog).toHaveAccessibleDescription('This can’t be undone.')
    expect(dialog).toHaveClass('top-1/2', 'left-1/2')

    await user.click(screen.getByRole('button', { name: 'Close' }))
    expect(screen.queryByRole('dialog')).not.toBeInTheDocument()
  })
})
