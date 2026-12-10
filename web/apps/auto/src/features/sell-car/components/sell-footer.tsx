import { Button } from '@bidding/ui/components/button'
import { t } from '@/lib/i18n'

type SellFooterProps = {
  onBack?: () => void
  // Save draft is offered once the draft can be stored (it needs a valid car and price).
  onSaveDraft?: () => void
  draftDisabled?: boolean
  primaryLabel: string
  primaryDisabled: boolean
  busy: boolean
  status?: string
  error?: string
}

// SellFooter (docs/design.md, Sell your car): Back / Save draft + the primary button, which is
// the step form's submit. Phone: a bar fixed to the bottom; tablet/desktop: inline under the step.
export function SellFooter({
  onBack,
  onSaveDraft,
  draftDisabled = false,
  primaryLabel,
  primaryDisabled,
  busy,
  status,
  error,
}: SellFooterProps) {
  return (
    <>
      {error && (
        <p role="alert" className="text-sm font-semibold text-error">
          {error}
        </p>
      )}
      <p role="status" className="text-sm text-muted empty:hidden">
        {status}
      </p>
      <div className="fixed inset-x-0 bottom-0 z-10 flex items-center gap-2 border-t border-line bg-bg px-4 pt-3 pb-[max(12px,env(safe-area-inset-bottom))] md:static md:z-auto md:border-0 md:px-0 md:pt-2 md:pb-0">
        {onBack && (
          <Button type="button" variant="ghost" className="h-12" onClick={onBack} disabled={busy}>
            {t('sell.back')}
          </Button>
        )}
        {onSaveDraft && (
          <Button type="button" variant="outline" className="h-12" onClick={onSaveDraft} disabled={busy || draftDisabled}>
            {t('sell.saveDraft')}
          </Button>
        )}
        <Button type="submit" className="ml-auto h-12 px-6" disabled={busy || primaryDisabled}>
          {primaryLabel}
        </Button>
      </div>
    </>
  )
}
