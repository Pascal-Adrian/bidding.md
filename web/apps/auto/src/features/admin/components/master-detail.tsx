import type { ReactNode } from 'react'
import { Car } from 'lucide-react'
import { cn } from '@bidding/ui/lib/utils'
import { chipStyles, type ChipKind } from '@/features/admin/utils/format'
import { t } from '@/lib/i18n'

// MasterDetail is the list + detail layout of the review queue and the finished auctions
// (docs/design.md §5): phone shows the list, then the detail alone with "← Back to list";
// tablet and desktop show both side by side (list 300 px, 380 px on desktop).
export function MasterDetail({
  list,
  detail,
  showDetail,
  onBack,
}: {
  list: ReactNode
  detail: ReactNode
  showDetail: boolean
  onBack: () => void
}) {
  return (
    <div className="mt-4 md:flex md:items-start md:gap-8 lg:gap-10">
      <div className={cn('md:w-75 md:flex-none lg:w-95', showDetail && 'hidden md:block')}>{list}</div>
      <div className={cn('min-w-0 flex-1', !showDetail && 'hidden md:block')}>
        <button
          type="button"
          onClick={onBack}
          className="mb-2 h-11 cursor-pointer font-semibold text-accent md:hidden"
        >
          ← {t('admin.backToList')}
        </button>
        {detail}
      </div>
    </div>
  )
}

// ListRow is one row of a master list: thumbnail, title, a line under it and a chip.
export function ListRow({
  title,
  sub,
  photo,
  chip,
  selected,
  onSelect,
}: {
  title: string
  sub: string
  photo?: string
  chip?: { label: string; kind: ChipKind }
  selected: boolean
  onSelect: () => void
}) {
  return (
    <li>
      <button
        type="button"
        onClick={onSelect}
        aria-current={selected ? 'true' : undefined}
        className={cn(
          'mb-1 flex w-full cursor-pointer items-center gap-3 rounded-xl p-3 text-left outline-none focus-visible:ring-[3px] focus-visible:ring-accent/40',
          selected ? 'md:bg-surface' : 'hover:bg-surface',
        )}
      >
        {photo ? (
          <img src={photo} alt="" className="h-12 w-16 flex-none rounded-lg object-cover" />
        ) : (
          <span className="flex h-12 w-16 flex-none items-center justify-center rounded-lg bg-placeholder" aria-hidden>
            <Car className="size-7 text-muted/60" strokeWidth={1.5} />
          </span>
        )}
        <span className="min-w-0 flex-1">
          <span className="block truncate font-bold">{title}</span>
          <span className="block truncate text-[13px] text-muted">{sub}</span>
        </span>
        {chip && <Chip kind={chip.kind}>{chip.label}</Chip>}
      </button>
    </li>
  )
}

export function Chip({ kind, children }: { kind: ChipKind; children: ReactNode }) {
  return (
    <span className={cn('inline-flex h-5.5 flex-none items-center rounded-md px-2 text-[12px] font-semibold whitespace-nowrap', chipStyles[kind])}>
      {children}
    </span>
  )
}

// Fact is one label/value row (review facts).
export function Fact({ label, children }: { label: string; children: ReactNode }) {
  return (
    <div className="flex justify-between gap-3 border-b border-line-soft py-2.25 text-sm">
      <dt className="text-muted">{label}</dt>
      <dd className="text-right font-semibold">{children}</dd>
    </div>
  )
}

// Eyebrow is the small uppercase line over a detail's title.
export function Eyebrow({ children }: { children: ReactNode }) {
  return <p className="text-xs font-bold tracking-[.05em] text-muted uppercase">{children}</p>
}

// SectionTitle is a 14/700 heading inside a detail.
export function SectionTitle({ children }: { children: ReactNode }) {
  return <h3 className="mb-1 text-sm font-bold">{children}</h3>
}
