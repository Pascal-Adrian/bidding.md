// Upstream: shadcn/ui "button" (Tailwind v4 / React 19), classes mapped to tokens per docs/design.md §2.
import type { ComponentProps } from 'react'
import { cva, type VariantProps } from 'class-variance-authority'
import { Slot } from 'radix-ui'

import { cn } from '../lib/utils'

// Sizes follow docs/design.md: touch targets never below 44 px (h-11),
// full-width form buttons 52 px (h-13), radius 12 px (rounded-xl).
const buttonVariants = cva(
  "inline-flex shrink-0 cursor-pointer items-center justify-center gap-2 rounded-xl text-[15px] font-semibold whitespace-nowrap transition-colors outline-none focus-visible:ring-[3px] focus-visible:ring-accent/40 disabled:pointer-events-none aria-invalid:border-error [&_svg]:pointer-events-none [&_svg]:shrink-0 [&_svg:not([class*='size-'])]:size-5",
  {
    variants: {
      variant: {
        default: 'bg-accent text-white hover:bg-accent/90 disabled:bg-line disabled:text-muted',
        destructive: 'bg-error text-white hover:bg-error/90 disabled:opacity-50',
        outline:
          'border border-line-strong bg-bg text-ink hover:bg-surface disabled:text-muted disabled:opacity-60',
        secondary: 'bg-surface text-ink hover:bg-line disabled:text-muted disabled:opacity-60',
        ghost: 'text-ink hover:bg-surface disabled:text-muted disabled:opacity-60',
        link: 'text-accent underline-offset-4 hover:underline disabled:opacity-50',
      },
      size: {
        default: 'h-11 px-5 has-[>svg]:px-4',
        form: 'h-13 w-full px-6 text-base',
        icon: 'size-11',
      },
    },
    defaultVariants: {
      variant: 'default',
      size: 'default',
    },
  },
)

type ButtonProps = ComponentProps<'button'> &
  VariantProps<typeof buttonVariants> & {
    asChild?: boolean
  }

function Button({
  className,
  variant = 'default',
  size = 'default',
  asChild = false,
  ...props
}: ButtonProps) {
  const Comp = asChild ? Slot.Root : 'button'

  return (
    <Comp
      data-slot="button"
      data-variant={variant}
      data-size={size}
      className={cn(buttonVariants({ variant, size, className }))}
      {...props}
    />
  )
}

export { Button, buttonVariants }
