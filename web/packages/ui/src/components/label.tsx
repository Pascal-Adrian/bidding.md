// Upstream: shadcn/ui "label" (Tailwind v4 / React 19), classes mapped to tokens per docs/design.md §2.
import type { ComponentProps } from 'react'
import { Label as LabelPrimitive } from 'radix-ui'

import { cn } from '../lib/utils'

// docs/design.md §4 Forms: label above the input, 14/600.
function Label({ className, ...props }: ComponentProps<typeof LabelPrimitive.Root>) {
  return (
    <LabelPrimitive.Root
      data-slot="label"
      className={cn(
        'flex items-center gap-2 text-sm leading-none font-semibold text-ink select-none group-data-[disabled=true]:pointer-events-none group-data-[disabled=true]:opacity-50 peer-disabled:cursor-not-allowed peer-disabled:opacity-50',
        className,
      )}
      {...props}
    />
  )
}

export { Label }
