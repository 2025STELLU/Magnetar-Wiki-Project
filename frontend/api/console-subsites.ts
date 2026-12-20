import { wFetch } from '~util/fetch-util'

const root = '/pw-api/console/subsites'

export interface Subsite {
  id: number
  slug: string
  title: string
  domain: string
  media_domain: string
}

export interface Subsites {
  base_domain: string
  sites: Subsite[]
}

export interface Availability {
  slug: string
  domain: string
  media_domain: string
  available: boolean
  reason: 'invalid' | 'reserved' | 'taken' | ''
}

export interface Assignment {
  roleId: number
  userId: number
  username: string
}

export interface SiteRoles {
  siteId: number
  roles: { id: number; name: string; slug: string }[]
  assignments: Assignment[]
  total: number
  pageSize: number
  offset: number
}

type Change = { siteId: number; username: string; roleId: number } & ({ action: 'grant' } | { action: 'revoke'; userId: number })

export function getSubsites(signal: AbortSignal) {
  return wFetch<Subsites>(root, { signal, cache: 'no-store' })
}

export function checkSubsite(slug: string, signal: AbortSignal) {
  return wFetch<Availability>(root + '/check?slug=' + encodeURIComponent(slug), { signal, cache: 'no-store' })
}

export function createSubsite(input: { slug: string; title: string; owner: string }) {
  return wFetch<Subsite>(root, { method: 'POST', sendJson: true, body: input })
}

export function getSiteRoles(siteId: number, offset: number, username: string, signal: AbortSignal) {
  const params = new URLSearchParams({ siteId: String(siteId), offset: String(offset) })
  if (username) params.set('username', username)
  return wFetch<SiteRoles>(root + '/roles?' + params, { signal, cache: 'no-store' })
}

export function changeSiteRole(input: Change) {
  return wFetch<SiteRoles>(root + '/roles', { method: 'POST', sendJson: true, body: input })
}

export interface SandboxQuotas {
  domain: string
  pages: number[]
}

export function getSandboxQuotas(signal: AbortSignal) {
  return wFetch<SandboxQuotas>(root + '/sandbox-quotas', { signal, cache: 'no-store' })
}

export function saveSandboxQuotas(pages: number[]) {
  return wFetch<SandboxQuotas>(root + '/sandbox-quotas', { method: 'POST', sendJson: true, body: { pages } })
}
