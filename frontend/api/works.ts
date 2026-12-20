import { wFetch } from '../util/fetch-util'

export const WORK_KINDS = ['story', 'chapter', 'poem', 'essay', 'lore', 'other'] as const
export const WORK_STATUSES = ['draft', 'feedback', 'published'] as const
export const SERIES_STATUSES = ['ongoing', 'complete', 'hiatus'] as const

export type WorkKind = (typeof WORK_KINDS)[number]
export type WorkStatus = (typeof WORK_STATUSES)[number]
export type SeriesStatus = (typeof SERIES_STATUSES)[number]

// A universe is a subsite; id is the site's id and url its origin.
export interface Universe {
  id: number
  slug: string
  url: string
  title: string
  summary: string
  works: number
}

export interface Work {
  kind: WorkKind
  status: WorkStatus
  summary: string
  warnings: string[]
  words: number
  minutes: number
  publishedAt: string | null
  updatedAt: string
}

export interface SeriesInfo {
  id: number
  universeId: number
  title: string
  summary: string
  status: SeriesStatus
  ownerId: number | null
  updatedAt: string
  canManage?: boolean
}

export interface Chapter {
  articleId: number
  pageId: string
  url: string
  title: string
  words: number
  status: WorkStatus
  position: number
}

export interface SandboxState {
  public: boolean
  canToggle: boolean
  used?: number
  limit?: number
}

export interface WorkPage {
  articleId: number
  // Page eligibility is independent of whether the viewer can edit it.
  eligible: boolean
  canEdit: boolean
  sandbox?: SandboxState
  universe: Universe | null
  work: Work | null
  series: { info: SeriesInfo; readerAvailable?: boolean; position: number; chapters: number; prev: Chapter | null; next: Chapter | null } | null
}

export interface SeriesPage {
  series: SeriesInfo
  universe: Universe
  chapters: Chapter[]
  words: number
  followers: number
  following: boolean
  canManage: boolean
}

export interface UniversePage {
  universe: Universe
  series: SeriesInfo[]
  canCreateSeries: boolean
}

export function getWorkPage(pageId: string) {
  return wFetch<WorkPage>(`/pw-api/works?op=work&page=${encodeURIComponent(pageId)}`, { cache: 'no-store' })
}

export function getSeries(id: number) {
  return wFetch<SeriesPage>(`/pw-api/works?op=series&id=${id}`, { cache: 'no-store' })
}

export function getUniverse() {
  return wFetch<UniversePage>('/pw-api/works?op=universe', { cache: 'no-store' })
}

export function getUniverses() {
  return wFetch<{ universes: Universe[] }>('/pw-api/works?op=universes', { cache: 'no-store' })
}

export type WorksAction =
  | { action: 'saveWork'; articleId: number; kind: WorkKind; status: WorkStatus; summary: string; warnings: string[] }
  | { action: 'createSeries'; title: string; summary?: string; status?: SeriesStatus }
  | { action: 'updateSeries'; id: number; title: string; summary: string; status: SeriesStatus }
  | { action: 'setChapters'; id: number; chapters: number[] }
  | { action: 'followSeries'; id: number; on: boolean }
  | { action: 'followAuthor'; id: number; on: boolean }
  | { action: 'setSandboxPublic'; articleId: number; on: boolean }
  | { action: 'setPageDock'; articleId: number; hidden: string[] }

export function changeWorks(body: WorksAction) {
  return wFetch<{ ok: boolean; id: number }>('/pw-api/works', { method: 'POST', sendJson: true, body })
}

export interface AuthorWork extends Work {
  pageId: string
  url: string
  title: string
  universe: string
  universeId: number
  seriesId: number | null
  rating: number
}

export interface AuthorPage {
  works: AuthorWork[]
  words: number
  followers: number
  following: boolean
  self: boolean
}

export function getAuthor(userId: number) {
  return wFetch<AuthorPage>(`/pw-api/works?op=author&user=${userId}`, { cache: 'no-store' })
}
