import { wFetch } from '../util/fetch-util'

export interface PageCategory {
  id: number
  name: string
  description: string
}

export interface CategoryOverride {
  role_id: number
  allow: string[]
  deny: string[]
}

export interface CategorySettings {
  is_indexed: boolean
  rating_mode: string
  create_tags: string
  theme_id: number | null
  nav_top: string
  nav_side: string
}

export interface PageCatDetail {
  category: PageCategory & { settings: CategorySettings; overrides: CategoryOverride[] }
  defaults: Pick<CategorySettings, 'rating_mode' | 'create_tags' | 'theme_id'>
  themes: { id: number; name: string }[]
  may_grant: boolean
  roles: { id: number; name: string; slug: string }[]
  permissions: { key: string; description: string }[]
}

export interface PageCatSaveBody {
  id?: number
  name: string
  description: string
  settings?: CategorySettings
  overrides?: CategoryOverride[]
}

const root = '/pw-api/console/page-categories/'

export function listPageCats() {
  return wFetch<{ categories: PageCategory[] }>(root + 'list')
}

export function getPageCat(id: number, signal: AbortSignal) {
  return wFetch<PageCatDetail>(root + 'detail?id=' + id, { signal })
}

export function savePageCat(body: PageCatSaveBody) {
  return wFetch<{ ok: boolean; id: number }>(root + 'save', {
    method: 'POST',
    sendJson: true,
    body,
  })
}

export function deletePageCat(id: number) {
  return wFetch<{ ok: boolean }>(root + 'delete', {
    method: 'POST',
    sendJson: true,
    body: { id },
  })
}
