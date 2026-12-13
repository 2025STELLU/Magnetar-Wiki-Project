import { wFetch } from '../util/fetch-util'
import { callModule } from './modules'

export interface FavouriteState {
  pageId: string
  articleId: number
  folderId: number | null
  favourites: number
  favourited: boolean
}

export async function favouriteArticle(pageId: string) {
  return await callModule<FavouriteState>({ module: 'rate', method: 'favourite', pageId })
}

export async function unfavouriteArticle(pageId: string) {
  return await callModule<FavouriteState>({ module: 'rate', method: 'unfavourite', pageId })
}

export async function fetchFavouriteState(pageId: string) {
  return await callModule<FavouriteState>({ module: 'rate', method: 'get_favourites', pageId })
}

export interface FavouriteFolder {
  id: number
  name: string
  count: number
}

export interface FavouriteEntry {
  articleId: number
  folderId: number | null
  pageId: string
  site: string
  url: string
  title: string
  addedAt: string
}

export interface FavouriteListing {
  page: number
  pages: number
  total: number
  allCount: number
  unfiled: number
  folders: FavouriteFolder[]
  favourites: Array<FavouriteEntry>
}

export function getFavourites(page: number, folderId?: number, q = '', signal?: AbortSignal) {
  const query = new URLSearchParams({ page: String(page) })
  if (folderId !== undefined) query.set('folderId', String(folderId))
  if (q.trim()) query.set('q', q.trim())
  return wFetch<FavouriteListing>(`/pw-api/favourites?${query}`, { signal, cache: 'no-store' })
}

export type FavouriteAction =
  | { action: 'create'; name: string }
  | { action: 'rename'; folderId: number; name: string }
  | { action: 'delete'; folderId: number }
  | { action: 'move'; articleId: number; folderId: number }
  | { action: 'remove'; articleId: number }

export function updateFavourite(body: FavouriteAction) {
  return wFetch<{ ok: boolean; folderId: number }>('/pw-api/favourites', { method: 'POST', sendJson: true, body })
}
