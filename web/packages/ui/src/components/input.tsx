// Upstream: shadcn/ui "input" (Tailwind v4 / React 19), classes mapped to tokens per docs/design.md §2.
import type { ComponentProps } from 'react'

import { cn } from '../lib/utils'

// docs/design.md §4 Forms: height 50 px, padding 0 14 px, 1 px line-strong border,
// radius 12 px, font 16 px on every breakpoint (smaller text makes iOS zoom in on focus).
function Input({ className, type, ...props }: ComponentProps<'input'>) {
  return (
    <input
      type={type}
      data-slot="input"
      className={cn(
        'h-12.5 w-full min-w-0 rounded-xl border border-line-strong bg-bg px-3.5 text-base text-ink transition-[color,box-shadow] outline-none selection:bg-accent selection:text-white placeholder:text-muted disabled:pointer-events-none disabled:cursor-not-allowed disabled:opacity-50',
        'focus-visible:border-accent focus-visible:ring-[3px] focus-visible:ring-accent/40',
        'aria-invalid:border-error aria-invalid:ring-error/20',
        className,
      )}
      {...props}
    />
  )
}

export { Input }
