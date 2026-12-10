// Upstream: shadcn/ui "switch" (Tailwind v4 / React 19), classes mapped to tokens per docs/design.md §2.
import type { ComponentProps } from 'react'
import { Switch as SwitchPrimitive } from 'radix-ui'

import { cn } from '../lib/utils'

// docs/design.md §4 Toggle: a 44 × 26 track (accent on, line-strong off) with a 20 px
// white knob, inside a 52 × 44 button so the touch target is ≥ 44 px. The Radix root is
// that button (role="switch" + aria-checked); the track is a span inside it. Upstream's
// size prop ("sm") is left out: there is no toggle below 44 px. Give it an aria-label
// (the row title) or a <Label htmlFor>.
function Switch({ className, ...props }: ComponentProps<typeof SwitchPrimitive.Root>) {
  return (
    <SwitchPrimitive.Root
      data-slot="switch"
      className={cn(
        'group/switch inline-flex h-11 w-13 shrink-0 cursor-pointer items-center justify-center rounded-xl outline-none focus-visible:ring-[3px] focus-visible:ring-accent/40 disabled:cursor-not-allowed disabled:opacity-50',
        className,
      )}
      {...props}
    >
      <span className="flex h-6.5 w-11 items-center rounded-full bg-line-strong px-0.75 transition-colors group-data-[state=checked]/switch:bg-accent">
        <SwitchPrimitive.Thumb
          data-slot="switch-thumb"
          className="pointer-events-none block size-5 rounded-full bg-white shadow-[0_1px_2px_rgba(0,0,0,.2)] transition-transform data-[state=checked]:translate-x-4.5 data-[state=unchecked]:translate-x-0"
        />
      </span>
    </SwitchPrimitive.Root>
  )
}

export { Switch }
