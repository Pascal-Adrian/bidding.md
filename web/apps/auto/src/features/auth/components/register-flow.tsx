import { useState } from 'react'
import { Link } from 'react-router'
import { Check } from 'lucide-react'
import { Button } from '@bidding/ui/components/button'
import {
  useGetMeQuery,
  useSendEmailCodeMutation,
  useSendPhoneCodeMutation,
  useVerifyEmailMutation,
  useVerifyPhoneMutation,
} from '@/features/auth/api/auth-api'
import { CodeForm } from '@/features/auth/components/code-form'
import { PhoneForm } from '@/features/auth/components/phone-form'
import { RegisterForm } from '@/features/auth/components/register-form'
import type { User } from '@/features/auth/types/user'
import { t } from '@/lib/i18n'

type Step = 'account' | 'phone' | 'phoneCode' | 'email' | 'done'

// Where a visitor starts: anonymous → account; a user who left half-way (or
// reloaded) → the first thing still to confirm.
function firstStep(user: User | undefined): Step {
  if (!user) return 'account'
  if (!user.phoneVerified) return 'phone'
  if (!user.emailVerified) return 'email'
  return 'done'
}

// Progress bar segments filled per step (docs/design.md §4 Auth screens; three
// segments since the email code became a sign-up step).
const filled: Record<Step, number> = { account: 1, phone: 2, phoneCode: 2, email: 3, done: 3 }

// RegisterFlow runs sign-up: account → phone → SMS code → email code → done.
// Each step is one backend call, so an error is shown and retried where it happened.
export function RegisterFlow() {
  const { data: user, isLoading } = useGetMeQuery()
  // null until the user moves on; until then the step follows the session.
  const [chosen, setChosen] = useState<Step | null>(null)
  const [phone, setPhone] = useState('') // E.164, after the SMS was sent

  const [sendPhoneCode] = useSendPhoneCodeMutation()
  const [verifyPhone] = useVerifyPhoneMutation()
  const [sendEmailCode] = useSendEmailCodeMutation()
  const [verifyEmail] = useVerifyEmailMutation()

  if (isLoading) {
    return (
      <p role="status" className="text-muted">
        {t('app.loading')}
      </p>
    )
  }

  const step = chosen ?? firstStep(user)

  return (
    <div>
      <div className="mb-5 flex gap-1.5" aria-hidden>
        {[1, 2, 3].map((segment) => (
          <span key={segment} className={`h-1 flex-1 rounded ${segment <= filled[step] ? 'bg-accent' : 'bg-line'}`} />
        ))}
      </div>

      {step === 'account' && (
        <RegisterForm eyebrow={t('register.step.account')} onRegistered={() => setChosen('phone')} />
      )}

      {step === 'phone' && (
        <PhoneForm
          eyebrow={t('register.step.phone')}
          defaultPhone={phone.replace(/^\+373/, '')}
          onSent={(sentTo) => {
            setPhone(sentTo)
            setChosen('phoneCode')
          }}
        />
      )}

      {step === 'phoneCode' && (
        <CodeForm
          eyebrow={t('register.step.phone')}
          title={t('register.phoneCode.title')}
          subtitle={
            <>
              {t('register.phoneCode.subtitle')} <strong className="font-semibold text-ink">{maskPhone(phone)}</strong>.
            </>
          }
          label={t('register.phoneCode.label')}
          verify={(code) => verifyPhone({ code }).unwrap()}
          resend={() => sendPhoneCode({ phone }).unwrap()}
          onVerified={() => setChosen(user?.emailVerified ? 'done' : 'email')}
          secondaryAction={
            <button
              type="button"
              onClick={() => setChosen('phone')}
              className="h-11 cursor-pointer font-semibold text-accent"
            >
              {t('register.changeNumber')}
            </button>
          }
        />
      )}

      {step === 'email' && (
        <CodeForm
          eyebrow={t('register.step.email')}
          title={t('register.email.title')}
          subtitle={
            <>
              {t('register.email.subtitle')} <strong className="font-semibold text-ink">{user?.email}</strong>.
            </>
          }
          label={t('register.email.label')}
          verify={(code) => verifyEmail({ code }).unwrap()}
          resend={() => sendEmailCode().unwrap()}
          onVerified={() => setChosen('done')}
        />
      )}

      {step === 'done' && (
        <div className="flex flex-col gap-4">
          <span className="flex size-14 items-center justify-center rounded-full bg-accent-soft text-accent">
            <Check className="size-7" strokeWidth={2.6} aria-hidden />
          </span>
          <h1 className="text-3xl font-extrabold tracking-[-0.03em]">{t('register.done.title')}</h1>
          <p className="text-ink-2">{t('register.done.text')}</p>
          <Button asChild size="form">
            <Link to="/">{t('register.done.cta')}</Link>
          </Button>
        </div>
      )}
    </div>
  )
}

// maskPhone shows +37369123456 as "+373 69 ••• 456", as in the design.
function maskPhone(e164: string): string {
  const national = e164.replace(/^\+373/, '')
  return `+373 ${national.slice(0, 2)} ••• ${national.slice(-3)}`
}
