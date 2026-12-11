// Upstream: shadcn/ui "sheet" (Tailwind v4 / React 19), classes mapped to tokens per docs/design.md §2.
import type { ComponentProps } from 'react'
import { X } from 'lucide-react'
import { Dialog as SheetPrimitive } from 'radix-ui'

import { cn } from '../lib/utils'

// A sheet is a Radix Dialog drawn from an edge of the screen. The project only uses the
// bottom sheet (docs/design.md §4: BidSheet, filter sheet), so "bottom" is the default.
// Upstream's enter/exit animations need tw-animate-css, which we don't install: the sheet
// opens and closes without animation.

function Sheet(props: ComponentProps<typeof SheetPrimitive.Root>) {
  return <SheetPrimitive.Root data-slot="sheet" {...props} />
}

function SheetTrigger(props: ComponentProps<typeof SheetPrimitive.Trigger>) {
  return <SheetPrimitive.Trigger data-slot="sheet-trigger" {...props} />
}

function SheetClose(props: ComponentProps<typeof SheetPrimitive.Close>) {
  return <SheetPrimitive.Close data-slot="sheet-close" {...props} />
}

function SheetPortal(props: ComponentProps<typeof SheetPrimitive.Portal>) {
  return <SheetPrimitive.Portal data-slot="sheet-portal" {...props} />
}

// Overlay: rgba(11,13,18,.55) — ink at 55 %.
function SheetOverlay({ className, ...props }: ComponentProps<typeof SheetPrimitive.Overlay>) {
  return (
    <SheetPrimitive.Overlay
      data-slot="sheet-overlay"
      className={cn('fixed inset-0 z-50 bg-ink/55', className)}
      {...props}
    />
  )
}

type SheetContentProps = ComponentProps<typeof SheetPrimitive.Content> & {
  side?: 'top' | 'right' | 'bottom' | 'left'
  // packages/ui has no strings of its own: pass the close button's label from the
  // app's locale file to show the button. Without it there is no close button
  // (the sheet still closes on Escape and on a tap on the overlay).
  closeLabel?: string
}

function SheetContent({ className, children, side = 'bottom', closeLabel, ...props }: SheetContentProps) {
  return (
    <SheetPortal>
      <SheetOverlay />
      <SheetPrimitive.Content
        data-slot="sheet-content"
        data-side={side}
        className={cn(
          'fixed z-50 flex flex-col bg-bg outline-none',
          side === 'right' && 'inset-y-0 right-0 h-full w-3/4 border-l border-line sm:max-w-sm',
          side === 'left' && 'inset-y-0 left-0 h-full w-3/4 border-r border-line sm:max-w-sm',
          side === 'top' && 'inset-x-0 top-0 h-auto border-b border-line',
          // docs/design.md §2: bottom sheet radius 18 px on the top corners; at most 88 % of the screen.
          side === 'bottom' && 'inset-x-0 bottom-0 max-h-[88dvh] rounded-t-[18px]',
          className,
        )}
        {...props}
      >
        {children}
        {closeLabel && (
          <SheetPrimitive.Close
            aria-label={closeLabel}
            className="absolute top-1.5 right-1.5 flex size-11 cursor-pointer items-center justify-center rounded-xl text-muted outline-none hover:bg-surface focus-visible:ring-[3px] focus-visible:ring-accent/40"
          >
            <X className="size-5" aria-hidden />
          </SheetPrimitive.Close>
        )}
      </SheetPrimitive.Content>
    </SheetPortal>
  )
}

function SheetHeader({ className, ...props }: ComponentProps<'div'>) {
  return <div data-slot="sheet-header" className={cn('flex flex-col gap-1.5 p-4', className)} {...props} />
}

function SheetFooter({ className, ...props }: ComponentProps<'div'>) {
  return <div data-slot="sheet-footer" className={cn('mt-auto flex flex-col gap-2 p-4', className)} {...props} />
}

function SheetTitle({ className, ...props }: ComponentProps<typeof SheetPrimitive.Title>) {
  return (
    <SheetPrimitive.Title
      data-slot="sheet-title"
      className={cn('text-xl font-extrabold text-ink', className)}
      {...props}
    />
  )
}

function SheetDescription({ className, ...props }: ComponentProps<typeof SheetPrimitive.Description>) {
  return (
    <SheetPrimitive.Description
      data-slot="sheet-description"
      className={cn('text-sm text-muted', className)}
      {...props}
    />
  )
}

export { Sheet, SheetTrigger, SheetClose, SheetContent, SheetHeader, SheetFooter, SheetTitle, SheetDescription }
