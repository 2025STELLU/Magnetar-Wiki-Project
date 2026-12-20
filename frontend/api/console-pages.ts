import { wFetch } from '../util/fetch-util'

export interface ConsolePage {
  id: number
  name: string
  title: string
  revisions: number
  updated_at: string
}

export interface ConsolePageDetail extends ConsolePage {
  summary: string
  locked: boolean
  can_delete: boolean
}

export async function listPages(q = '', offset = 0, signal?: AbortSignal, category = '') {
  return await wFetch<{ pages: ConsolePage[]; total: number; can_manage_permissions: boolean; categories: string[]; can_batch: boolean }>(
    `/pw-api/console/pages/list?q=${encodeURIComponent(q)}&offset=${offset}${category ? `&c=${encodeURIComponent(category)}` : ''}`,
    { signal },
  )
}

export async function getPageDetail(name: string, signal?: AbortSignal) {
  return await wFetch<{ page: ConsolePageDetail }>(
    `/pw-api/console/pages/detail?name=${encodeURIComponent(name)}`,
    { signal },
  )
}

export function getPageDetailByID(id: number, signal: AbortSignal) {
  return wFetch<{ page: ConsolePageDetail }>(`/pw-api/console/pages/detail?id=${id}`, { signal, cache: 'no-store' })
}

export async function deletePage(name: string) {
  return await wFetch<{ ok: boolean }>('/pw-api/console/pages/delete', {
    method: 'POST',
    sendJson: true,
    body: { name },
  })
}

export type PageSubject = { role_id: number; username?: never } | { role_id?: never; username: string; user_id?: number }

export type PageRule = PageSubject & { permission: string; allowed: boolean }

export interface PagePermissions {
  can_preview_members: boolean
  page_id: number
  name: string
  protected: boolean
  locked: boolean
  roles: { id: number; slug: string; name: string }[]
  permissions: { key: string; description: string; may_grant: boolean }[]
  rules: PageRule[]
  revision: string
}

const permissionsURL = (name: string) => '/pw-api/console/pages/permissions?name=' + encodeURIComponent(name)

export function getPagePermissions(name: string, signal: AbortSignal) {
  return wFetch<PagePermissions>(permissionsURL(name), { signal, cache: 'no-store' })
}

export function savePagePermissions(page: PagePermissions, rules: PageRule[]) {
  return wFetch<{ ok: boolean }>(permissionsURL(page.name), {
    method: 'PUT',
    sendJson: true,
    body: { page_id: page.page_id, revision: page.revision, rules },
  })
}

export type PageAccess = Record<'read' | 'edit' | 'manage', { allowed: boolean; reason: string; role_id?: number }>

export function previewPageAccess(page: PagePermissions, target: 'self' | 'guest' | number, signal: AbortSignal) {
  const selection = typeof target === 'number' ? { as: 'member', rule: target } : { as: target }
  return wFetch<PageAccess>('/pw-api/console/pages/permissions/preview?name=' + encodeURIComponent(page.name), {
    method: 'POST',
    sendJson: true,
    cache: 'no-store',
    redirect: 'error',
    mode: 'same-origin',
    signal,
    body: { page_id: page.page_id, revision: page.revision, ...selection },
  })
}


export type PageBatchAction = 'index' | 'noindex' | 'revert' | 'delete'
export type PageBatchState = 'ok' | 'unavailable' | 'no_history' | 'failed'

export function applyPageBatch(action: PageBatchAction, pages: Pick<ConsolePage, 'id' | 'name'>[], steps: number) {
  return wFetch<{ results: { id: number; state: PageBatchState }[] }>('/pw-api/console/pages/batch', {
    method: 'POST',
    sendJson: true,
    cache: 'no-store',
    body: { action, pages: pages.map(({ id, name }) => ({ id, name })), steps, confirmed: true },
  })
}
