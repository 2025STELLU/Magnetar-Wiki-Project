import { t } from '../util/i18n'
import type { RatingTotals } from './article-rating-model'

type Update = (rating: RatingTotals & { ownVote?: number | null }) => void
const widgets = new WeakMap<HTMLElement, Update>()

export function bindInlineRating(node: HTMLElement, update: Update) {
  widgets.set(node, update)
}

export function syncInlineRatings(pageId: string, rating: RatingTotals & { ownVote?: number | null }) {
  for (const node of document.querySelectorAll<HTMLElement>('.w-rate-module[data-page-id], .w-stars-rate-module[data-page-id]')) {
    if (node.dataset.pageId === pageId) widgets.get(node)?.(rating)
  }
}

// Keep the authored module's markup and styling, masking only its actions after
// the server has explicitly denied voting on this page.
export function allowInlineRating(node: HTMLElement, actions: HTMLElement[]) {
  const raw = document.getElementById('page-options-container')?.dataset.config
  if (!raw) return true
  let config: { pageId?: string; canRate?: boolean; isAnonymous?: boolean }
  try {
    config = JSON.parse(raw)
  } catch {
    return true
  }
  if (config?.pageId !== node.dataset.pageId || config?.canRate !== false) return true
  for (const action of actions) action.style.display = 'none'
  const note = document.createElement(config.isAnonymous ? 'a' : 'span')
  note.className = 'mw-legacy-rating-note'
  if (note instanceof HTMLAnchorElement) {
    note.href = `/-/login?to=${encodeURIComponent(window.location.href)}`
    note.textContent = t('articles.rating.login')
  } else {
    note.textContent = t('articles.rating.read-only')
  }
  node.after(note)
  return false
}
