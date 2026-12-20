import { callModule } from './modules'

export interface SearchModuleParams {
  q?: string
  author?: string
  tags?: string
  category?: string
  datefrom?: string
  dateto?: string
  // 'all' searches every site the reader may read; empty searches this one.
  scope?: string
  offset?: number
}

export interface SearchResultItem {
  title: string
  category?: string
  url: string
  excerpt: string
  words: string[]
  author: { name: string; url: string } | null
  tags: string[]
  comments: number
  createdAt: string | null
  updatedAt: string | null
  rating: string | null
  // Set on a search across sites: the site the page belongs to.
  site?: string
}

export interface SearchModuleResponse {
  results: SearchResultItem[]
  hasMore: boolean
  total: number
}

export async function searchModule(params: SearchModuleParams) {
  return await callModule<SearchModuleResponse>({ module: 'search', method: 'search', params })
}

export type SuggestField = 'author' | 'tags' | 'category'

export interface SuggestItem {
  value: string
  label: string
}

export async function suggestSearch(field: SuggestField, q: string) {
  const resp = await callModule<{ items: SuggestItem[] }>({ module: 'search', method: 'suggest', params: { field, q } })
  return resp.items
}
