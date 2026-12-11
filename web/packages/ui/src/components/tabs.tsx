// Upstream: shadcn/ui "tabs" (Tailwind v4 / React 19), classes mapped to tokens per docs/design.md §2.
import type { ComponentProps } from 'react'
import { cva, type VariantProps } from 'class-variance-authority'
import { Tabs as TabsPrimitive } from 'radix-ui'

import { cn } from '../lib/utils'

// Two looks, as upstream's two list variants:
//   line    — text tabs, no pills: active = ink 700 + 2 px accent underline, inactive = muted 500
//             (docs/design.md §4 Tabs; list tabs, My activity tabs). Scrolls sideways on phone.
//   default — segmented control: surface container, padding 4, radius 12; options 40 px,
//             selected = white with a subtle shadow (§4 Toggle and segmented control;
//             Terms/Privacy switch, currency, reserve).
// Only horizontal tabs are designed, so upstream's vertical-orientation classes are left out.

function Tabs({ className, ...props }: ComponentProps<typeof TabsPrimitive.Root>) {
  return <TabsPrimitive.Root data-slot="tabs" className={cn('flex flex-col gap-2', className)} {...props} />
}

const tabsListVariants = cva('group/tabs-list flex items-center', {
  variants: {
    variant: {
      default: 'inline-flex w-fit flex-wrap gap-1 rounded-xl bg-surface p-1',
      line: 'gap-5 overflow-x-auto [scrollbar-width:none]',
    },
  },
  defaultVariants: {
    variant: 'default',
  },
})

function TabsList({
  className,
  variant = 'default',
  ...props
}: ComponentProps<typeof TabsPrimitive.List> & VariantProps<typeof tabsListVariants>) {
  return (
    <TabsPrimitive.List
      data-slot="tabs-list"
      data-variant={variant}
      className={cn(tabsListVariants({ variant }), className)}
      {...props}
    />
  )
}

function TabsTrigger({ className, ...props }: ComponentProps<typeof TabsPrimitive.Trigger>) {
  return (
    <TabsPrimitive.Trigger
      data-slot="tabs-trigger"
      className={cn(
        'inline-flex flex-none cursor-pointer items-center justify-center gap-1.5 text-sm whitespace-nowrap outline-none focus-visible:ring-[3px] focus-visible:ring-accent/40 disabled:pointer-events-none disabled:opacity-50 [&_svg]:pointer-events-none [&_svg]:shrink-0',
        // segmented
        'group-data-[variant=default]/tabs-list:h-10 group-data-[variant=default]/tabs-list:rounded-[9px] group-data-[variant=default]/tabs-list:px-4 group-data-[variant=default]/tabs-list:font-semibold group-data-[variant=default]/tabs-list:text-muted',
        'group-data-[variant=default]/tabs-list:data-[state=active]:bg-bg group-data-[variant=default]/tabs-list:data-[state=active]:text-ink group-data-[variant=default]/tabs-list:data-[state=active]:shadow-[0_1px_2px_rgba(0,0,0,.08)]',
        // line: 44 px tall, underline drawn inside the bottom edge
        'group-data-[variant=line]/tabs-list:h-11 group-data-[variant=line]/tabs-list:font-medium group-data-[variant=line]/tabs-list:text-muted group-data-[variant=line]/tabs-list:hover:text-ink',
        'group-data-[variant=line]/tabs-list:data-[state=active]:font-bold group-data-[variant=line]/tabs-list:data-[state=active]:text-ink group-data-[variant=line]/tabs-list:data-[state=active]:shadow-[inset_0_-2px_0_var(--color-accent)]',
        className,
      )}
      {...props}
    />
  )
}

function TabsContent({ className, ...props }: ComponentProps<typeof TabsPrimitive.Content>) {
  return <TabsPrimitive.Content data-slot="tabs-content" className={cn('flex-1 outline-none', className)} {...props} />
}

export { Tabs, TabsList, TabsTrigger, TabsContent, tabsListVariants }
