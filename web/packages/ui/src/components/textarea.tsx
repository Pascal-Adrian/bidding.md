// Upstream: shadcn/ui "textarea" (Tailwind v4 / React 19), classes mapped to tokens per docs/design.md §2.
import type { ComponentProps } from 'react'

import { cn } from '../lib/utils'

// docs/design.md §4 Forms: same border, radius and 16 px font as Input; padding 12 14; grows
// vertically only.
function Textarea({ className, ...props }: ComponentProps<'textarea'>) {
  return (
    <textarea
      data-slot="textarea"
      className={cn(
        'min-h-32 w-full min-w-0 resize-y rounded-xl border border-line-strong bg-bg px-3.5 py-3 text-base text-ink transition-[color,box-shadow] outline-none placeholder:text-muted disabled:cursor-not-allowed disabled:opacity-50',
        'focus-visible:border-accent focus-visible:ring-[3px] focus-visible:ring-accent/40',
        'aria-invalid:border-error aria-invalid:ring-error/20',
        className,
      )}
      {...props}
    />
  )
}

export { Textarea }
