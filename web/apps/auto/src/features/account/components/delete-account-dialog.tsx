import { useState, type FormEvent } from 'react'
import { Button } from '@bidding/ui/components/button'
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogHeader,
  DialogTitle,
} from '@bidding/ui/components/dialog'
import { Label } from '@bidding/ui/components/label'
import { PasswordInput } from '@bidding/ui/components/password-input'
import { useDeleteAccountMutation } from '@/features/account/api/account-api'
import { apiError } from '@/features/account/utils/api-error'
import { t } from '@/lib/i18n'

type DeleteAccountDialogProps = {
  open: boolean
  onOpenChange: (open: boolean) => void
  onDeleted: () => void
}

// DeleteAccountDialog asks for the password. The API refuses while a listing, a leading bid or
// a deal is still running (409 account_has_obligations, with counts): the dialog lists them.
export function DeleteAccountDialog({ open, onOpenChange, onDeleted }: DeleteAccountDialogProps) {
  const [deleteAccount, { isLoading }] = useDeleteAccountMutation()
  const [password, setPassword] = useState('')
  const [error, setError] = useState<string[] | null>(null)

  const onSubmit = async (e: FormEvent) => {
    e.preventDefault()
    setError(null)
    try {
      await deleteAccount(password).unwrap()
      onDeleted()
    } catch (err) {
      const { code, fields } = apiError(err)
      if (code === 'account_has_obligations') {
        const lines = [t('settings.delete.obligations')]
        const n = (k: string) => Number(fields[k] ?? 0)
        if (n('listings') > 0) lines.push(t('settings.delete.listings', { count: n('listings') }))
        if (n('leadingBids') > 0) lines.push(t('settings.delete.leadingBids', { count: n('leadingBids') }))
        if (n('deals') > 0) lines.push(t('settings.delete.deals', { count: n('deals') }))
        setError(lines)
      } else if (code === 'wrong_password') {
        setError([t('settings.error.wrongPassword')])
      } else if (code === 'rate_limited') {
        setError([t('settings.error.rateLimited')])
      } else {
        setError([t('settings.saveFailed')])
      }
    }
  }

  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent closeLabel={t('common.close')}>
        <DialogHeader>
          <DialogTitle>{t('settings.delete.title')}</DialogTitle>
          <DialogDescription>{t('settings.delete.body')}</DialogDescription>
        </DialogHeader>
        <form onSubmit={(e) => void onSubmit(e)} className="space-y-4">
          {error && (
            <div role="alert" className="space-y-0.5 text-sm font-semibold text-error">
              {error.map((line) => (
                <p key={line}>{line}</p>
              ))}
            </div>
          )}
          <div className="space-y-1.5">
            <Label htmlFor="delete-password">{t('auth.password')}</Label>
            <PasswordInput
              id="delete-password"
              autoComplete="current-password"
              showLabel={t('auth.showPassword')}
              hideLabel={t('auth.hidePassword')}
              value={password}
              onChange={(e) => setPassword(e.target.value)}
            />
          </div>
          <Button type="submit" variant="destructive" size="form" disabled={!password || isLoading}>
            {t('settings.delete.confirm')}
          </Button>
        </form>
      </DialogContent>
    </Dialog>
  )
}
