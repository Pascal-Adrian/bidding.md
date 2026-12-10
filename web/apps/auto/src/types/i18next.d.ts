import 'i18next'
import type en from '@/locales/en.json'

// Registers en.json with i18next's types: t() accepts only its keys, and a message with
// {{placeholders}} needs a value for each one (strictInterpolationChecks, on by default in v27).
// Keys are flat ("login.title"), so the dot is not a nesting separator.
declare module 'i18next' {
  interface CustomTypeOptions {
    defaultNS: 'translation'
    keySeparator: false
    resources: { translation: typeof en }
  }
}
