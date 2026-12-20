import { wFetch } from '../util/fetch-util'

export interface ConsoleInvite {
  id: number
  delivery: string
  wikidot_name: string
  url: string
  email: string
  kind: string
  created_at: string
  activated_at: string | null
  activated_by: string
}

export interface SuspiciousUser {
  id: number
  username: string
  ip: string | null
}

export async function listInvites(page: number, status: string) {
  return await wFetch<{ invites: ConsoleInvite[]; more: boolean }>(
    '/pw-api/console/invites/list?page=' + page + '&status=' + encodeURIComponent(status),
  )
}

export type InviteMode = 'link' | 'mail' | 'claim' | 'activate'
export interface ConsoleInviteOptions {
  can_invite: boolean
  mail_available: boolean
  can_claim: boolean
  roles: { id: number; name: string }[]
  waiting: { id: number; name: string }[]
}

export function listInviteOptions(q = '', signal?: AbortSignal) {
  return wFetch<ConsoleInviteOptions>('/pw-api/console/invites/options?q=' + encodeURIComponent(q), { cache: 'no-store', signal })
}

export function createInvite(body: { mode: InviteMode; email: string; target: number; roles: number[] }) {
  return wFetch<{ ok: boolean; url?: string; sent?: boolean }>('/pw-api/console/invites/create', {
    method: 'POST',
    sendJson: true,
    body,
    cache: 'no-store',
  })
}

export function resendInvite(id: number) {
  return wFetch<{ ok: boolean; sent: boolean }>('/pw-api/console/invites/resend', { method: 'POST', sendJson: true, body: { id } })
}

export async function revokeInvite(id: number) {
  return await wFetch<{ ok: boolean }>('/pw-api/console/invites/revoke', {
    method: 'POST',
    sendJson: true,
    body: { id },
  })
}

export async function listSuspiciousUsers() {
  return await wFetch<{ users: SuspiciousUser[] }>('/pw-api/console/invites/suspicious')
}

export async function clearSuspiciousAddresses(userId?: number) {
  return await wFetch<{ ok: boolean; cleared: number }>('/pw-api/console/invites/suspicious', {
    method: 'POST',
    sendJson: true,
    body: userId ? { user_id: userId } : {},
  })
}
