import { useState } from 'react'
import { Link } from 'react-router'
import { Check } from 'lucide-react'
import { Button } from '@bidding/ui/components/button'
import { ResetPasswordForm } from '@/features/auth/components/reset-password-form'
import { ResetRequestForm } from '@/features/auth/components/reset-request-form'
import { t } from '@/lib/i18n'

type Step = 'email' | 'code' | 'done'

// ResetFlow runs the password reset (docs/design.md §4 Reset password): email → code + new
// password → "Password changed" + "Log in". The reset signs the user out everywhere, so it
// ends at the login page.
export function ResetFlow() {
  const [step, setStep] = useState<Step>('email')
  const [email, setEmail] = useState('')

  if (step === 'email') {
    return (
      <ResetRequestForm
        defaultEmail={email}
        onSent={(sentTo) => {
          setEmail(sentTo)
          setStep('code')
        }}
      />
    )
  }

  if (step === 'code') {
    return <ResetPasswordForm email={email} onReset={() => setStep('done')} onChangeEmail={() => setStep('email')} />
  }

  return (
    <div className="flex flex-col gap-4">
      <span className="flex size-14 items-center justify-center rounded-full bg-accent-soft text-accent">
        <Check className="size-7" strokeWidth={2.6} aria-hidden />
      </span>
      <h1 className="text-3xl font-extrabold tracking-[-0.03em]">{t('reset.done.title')}</h1>
      <p className="text-ink-2">{t('reset.done.text')}</p>
      <Button asChild size="form">
        <Link to="/login">{t('reset.done.cta')}</Link>
      </Button>
    </div>
  )
}
