import en from '@/locales/en.json'

// Keys of the English locale file are the source of truth for all UI strings.
export type MessageKey = keyof typeof en

const messages: Record<MessageKey, string> = en

// t returns the UI string for key. Romanian and Russian are added after the MVP
// by choosing another locale file here.
export function t(key: MessageKey): string {
  return messages[key]
}
