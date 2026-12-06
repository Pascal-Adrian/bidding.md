import { t } from '@/lib/i18n'

export function MainErrorFallback() {
  return (
    <div role="alert" className="flex min-h-dvh flex-col items-center justify-center gap-4 px-4">
      <h1 className="text-2xl font-bold">{t('error.title')}</h1>
      <button
        type="button"
        onClick={() => window.location.reload()}
        className="h-11 rounded-xl bg-accent px-5 font-semibold text-white"
      >
        {t('error.reload')}
      </button>
    </div>
  )
}
