import { wFetch } from '../util/fetch-util'

export type AdminLogAction = '' | 'create' | 'change' | 'delete'

export interface AdminLogEntry {
  id: number
  actor: string
  action: string
  screen: string
  screen_label: string
  target: string
  detail: string
  created_at: string
}

export interface LogModule {
  screen: string
  label: string
}

export async function listAdminLog(actor: string, action: AdminLogAction, offset = 0, screen = '') {
  const params = new URLSearchParams()
  if (actor) params.set('actor', actor)
  if (action) params.set('action', action)
  params.set('offset', String(offset))
  if (screen) params.set('screen', screen)
  return await wFetch<{ entries: AdminLogEntry[]; total: number; screens: LogModule[] }>(
    `/pw-api/console/admin-log/list?${params.toString()}`
  )
}
