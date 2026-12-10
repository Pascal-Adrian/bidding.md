import i18next from 'i18next'
import en from '@/locales/en.json'

// All UI strings live in src/locales/en.json; src/types/i18next.d.ts registers its keys, so
// t('no.such.key') fails the type check. Placeholders are {{name}}: t('timer.days', { count: 4 }).
// Romanian and Russian are added after the MVP as more resources here.
//
// initAsync: false with inline resources makes init synchronous, so t() already works at
// module load (zod schemas build their messages then).
void i18next.init({
  lng: 'en',
  fallbackLng: 'en',
  initAsync: false,
  resources: { en: { translation: en } },
  keySeparator: false, // flat keys: "login.title" is one key, not login → title
  nsSeparator: false, // a ":" in a key is not a namespace
  interpolation: {
    escapeValue: false, // React escapes on render
  },
})

export const t = i18next.t.bind(i18next)

export type MessageKey = keyof typeof en
