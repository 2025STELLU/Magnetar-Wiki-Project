import { wFetch } from '../util/fetch-util'
import type { ConsoleUserEntry } from './console'

export interface DirectoryUser extends ConsoleUserEntry {
  type: string
  state: string
  wikidot_username?: string
  email?: string
}

export interface DirectoryPage {
  users: DirectoryUser[]
  roles: { id: number; name: string }[]
  total: number
  page: number
  page_size: number
  see_email: boolean
}

export function listConsoleUsers(query: URLSearchParams, signal: AbortSignal) {
  return wFetch<DirectoryPage>(`/pw-api/console/users/list?${query}`, { signal })
}
