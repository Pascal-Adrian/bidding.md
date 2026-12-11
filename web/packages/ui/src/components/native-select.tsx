// Upstream: shadcn/ui "native-select" (Tailwind v4 / React 19), classes mapped to tokens per docs/design.md §2.
import type { ComponentProps } from 'react'
import { ChevronDown } from 'lucide-react'

import { cn } from '../lib/utils'

// A native <select> with the Input's look (docs/design.md §4 Forms): the phone's own picker on
// mobile, keyboard and screen readers for free. The chevron is drawn over it.
function NativeSelect({ className, ...props }: ComponentProps<'select'>) {
  return (
    <div className="relative" data-slot="native-select-wrapper">
      <select
        data-slot="native-select"
        className={cn(
          'h-12.5 w-full min-w-0 cursor-pointer appearance-none rounded-xl border border-line-strong bg-bg pr-10 pl-3.5 text-base text-ink outline-none disabled:cursor-not-allowed disabled:opacity-50',
          'focus-visible:border-accent focus-visible:ring-[3px] focus-visible:ring-accent/40',
          'aria-invalid:border-error aria-invalid:ring-error/20',
          className,
        )}
        {...props}
      />
      <ChevronDown className="pointer-events-none absolute top-1/2 right-3.5 size-4.5 -translate-y-1/2 text-muted" aria-hidden />
    </div>
  )
}

export { NativeSelect }
