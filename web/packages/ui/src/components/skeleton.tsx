// Upstream: shadcn/ui "skeleton" (Tailwind v4 / React 19), classes mapped to tokens per docs/design.md §2.
import type { ComponentProps } from 'react'

import { cn } from '../lib/utils'

// Loading placeholder for cards and rows. Upstream's bg-accent is shadcn's light grey;
// ours is the image placeholder colour. Give it a size and radius at the call site.
function Skeleton({ className, ...props }: ComponentProps<'div'>) {
  return (
    <div
      data-slot="skeleton"
      aria-hidden
      className={cn('animate-pulse rounded-md bg-placeholder', className)}
      {...props}
    />
  )
}

export { Skeleton }
