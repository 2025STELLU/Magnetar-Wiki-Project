import { language } from '~util/i18n'
import source from '../locales/chat/zh-hans.json'
import english from '../locales/chat/en.json'
export type ChatKey = keyof typeof source
const en: Record<ChatKey, string> = english
export function ct(key: ChatKey, n?: number): string {
  const text = (language() === 'en' ? en : source)[key]
  return n === undefined ? text : text.replace('{n}', String(n))
}
