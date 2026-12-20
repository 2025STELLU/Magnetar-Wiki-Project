import { wFetch } from '../util/fetch-util'
import type { AdminLogEntry } from './console-adminlog'

export type ConsoleMailStatus = 'tls-configured' | 'disabled' | 'invalid'

export interface ConsoleOverview {
  mail_status?: ConsoleMailStatus
  users?: number
  articles?: number
  pending_reports?: number
  pending_tickets?: number
  pending_applications?: number
  open_invites?: number
  tools: string[]
  site_summary?: { title: string; home_page: string; language: string; time_zone: string; rating_mode: string; tag_policy: string }
  recent_actions?: AdminLogEntry[]
  recent_changes?: {
    title: string
    page: string
    author: string
    profile: string
    revision: number
    comment: string
    flags: { id: string; label: string }[]
    at: string
  }[]
  edit_pages: Partial<Record<'home' | 'top' | 'side', string>>
}

export interface LevelConfig {
  thresholds: number[]
  prefix: string
}

export async function getConsoleOverview() {
  return await wFetch<ConsoleOverview>('/pw-api/console/overview')
}

export async function getLevelConfig() {
  return await wFetch<LevelConfig>('/pw-api/console/levels')
}

export async function saveLevelConfig(cfg: LevelConfig) {
  return await wFetch<{ ok: boolean }>('/pw-api/console/levels', { method: 'POST', sendJson: true, body: cfg })
}

export interface ConsoleUserEntry {
  id: number
  username: string
  display_name: string
  level: number
}

export interface NameStyleConfig {
  font_family: string
  color: string
  gradient_from: string
  gradient_to: string
  gradient_direction: string
}

export const EMPTY_NAME_STYLE: NameStyleConfig = {
  font_family: '',
  color: '',
  gradient_from: '',
  gradient_to: '',
  gradient_direction: '',
}

export async function searchConsoleUsers(q: string) {
  return await wFetch<{ users: ConsoleUserEntry[] }>(`/pw-api/console/users/search?q=${encodeURIComponent(q)}`)
}

export async function getUserNameStyle(userId: number) {
  return await wFetch<{ style: NameStyleConfig | null }>(
    `/pw-api/console/users/style?user_id=${encodeURIComponent(String(userId))}`
  )
}

export async function saveUserNameStyle(userId: number, style: NameStyleConfig) {
  return await wFetch<{ ok: boolean }>('/pw-api/console/users/style', {
    method: 'POST',
    sendJson: true,
    body: { user_id: userId, ...style },
  })
}
