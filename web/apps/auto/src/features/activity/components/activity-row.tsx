import { Link } from 'react-router'
import { Car, Clock } from 'lucide-react'
import { Button } from '@bidding/ui/components/button'
import { cn } from '@bidding/ui/lib/utils'
import type { ChipKind, RowView } from '@/features/activity/utils/rows'
import { t } from '@/lib/i18n'

const chipStyles: Record<ChipKind, string> = {
  neutral: 'bg-surface text-ink-2',
  soft: 'bg-accent-soft text-accent',
  accent: 'bg-accent text-white',
  dark: 'bg-ink text-white',
}

type ActivityRowProps = {
  row: RowView
  onRelist?: (listingId: string) => void
  relisting?: boolean
}

// ActivityRow (docs/design.md §4 My activity): thumb, status chip (+ timer), title, meta line,
// amount + label, optional action. Phone stacks the amount and the action under the text;
// tablet adds the amount column, desktop the action column.
export function ActivityRow({ row, onRelist, relisting = false }: ActivityRowProps) {
  const thumb = (
    <span className="flex h-14.25 w-19 flex-none items-center justify-center overflow-hidden rounded-[10px] bg-placeholder md:h-18 md:w-24">
      {row.photoUrl ? (
        <img src={row.photoUrl} alt="" loading="lazy" className="size-full object-cover" />
      ) : (
        <Car className="size-6 text-muted/60" strokeWidth={1.4} aria-hidden />
      )}
    </span>
  )

  return (
    <div className="flex gap-3.5 py-4 md:items-center md:gap-4.5">
      {row.href ? (
        <Link to={row.href} tabIndex={-1} aria-hidden>
          {thumb}
        </Link>
      ) : (
        thumb
      )}

      <div className="min-w-0 flex-1 md:flex md:items-center md:gap-6">
        <div className="min-w-0 flex-1">
          <div className="flex flex-wrap items-center gap-2">
            <span className={cn('inline-flex h-6 items-center rounded-md px-2 text-[12px] font-bold', chipStyles[row.chip.kind])}>
              {t(row.chip.label)}
            </span>
            {row.timer && (
              <span className="inline-flex items-center gap-1 font-mono text-[13px] font-semibold text-ink-2">
                <Clock className="size-3.5" aria-hidden />
                {row.timer}
              </span>
            )}
          </div>
          <p className="truncate pt-1.5 text-[15px] font-bold">
            {row.href ? (
              <Link to={row.href} className="hover:text-accent">
                {row.title}
              </Link>
            ) : (
              row.title
            )}
          </p>
          {row.sub && <p className="line-clamp-2 text-sm text-muted">{row.sub}</p>}
        </div>

        {row.amount && (
          <div className="pt-2 md:w-40 md:flex-none md:pt-0 md:text-right">
            <p className="text-[17px] font-extrabold tabular-nums">{row.amount}</p>
            <p className="text-[13px] text-muted">{row.amountLabel}</p>
          </div>
        )}

        {row.action && (
          <div className="pt-3 md:w-34 md:flex-none md:pt-0 md:text-right">
            {row.action.kind === 'link' ? (
              <Button asChild variant={row.action.primary ? 'default' : 'outline'} className="w-full md:w-auto">
                <Link to={row.action.to}>{t(row.action.label)}</Link>
              </Button>
            ) : (
              <Button
                className="w-full md:w-auto"
                disabled={relisting}
                onClick={() => row.action?.kind === 'relist' && onRelist?.(row.action.listingId)}
              >
                {t(row.action.label)}
              </Button>
            )}
          </div>
        )}
      </div>
    </div>
  )
}
