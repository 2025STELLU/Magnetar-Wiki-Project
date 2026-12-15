import { callModule } from './modules'
import { UserData } from './user'

export type RatingMode = 'disabled' | 'updown' | 'stars'

export interface ModuleRateResponse {
  pageId: string
  rating: number
  voteCount: number

  popularity: number
  ratingMode: RatingMode
}

export interface ModuleRateVote {
  user: UserData
  value: number
  date?: string
  visualGroup?: string
  visualGroupIndex?: number
}

export interface ModuleRateVotesResponse {
  pageId: string
  rating: number
  mode: RatingMode
  votes: Array<ModuleRateVote>
  voteCount: number
  ownVote: number | null
  popularity: number
}

export interface ModuleRateRequest {
  pageId: string
  value: number | null
}

export async function ratePage({ pageId, value }: ModuleRateRequest): Promise<ModuleRateResponse> {
  return await callModule<ModuleRateResponse>({ module: 'rate', method: 'rate', pageId, params: { value } })
}

export async function fetchPageRating(pageId: string) {
  return await callModule<ModuleRateResponse>({ module: 'rate', method: 'get_rating', pageId })
}

export async function fetchPageVotes(pageId: string, signal?: AbortSignal) {
  return await callModule<ModuleRateVotesResponse>({ module: 'rate', method: 'get_votes', pageId }, signal)
}

export function notifyInlineRatingChange(pageId: string) {
  window.postMessage({ type: 'rate_updated', pageId }, window.location.origin)
}
