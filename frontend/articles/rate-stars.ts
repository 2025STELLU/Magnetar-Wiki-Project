import { t } from '~util/i18n'
import { sprintf } from 'sprintf-js'
import { ModuleRateResponse, notifyInlineRatingChange, ratePage } from '../api/rate'
import { showErrorModal } from '../util/wikidot-modal'
import { allowInlineRating, bindInlineRating } from './rate-inline-sync'

async function onClick(e: MouseEvent, pageId: string, vote: number | null): Promise<ModuleRateResponse | undefined> {
  e.preventDefault()
  e.stopPropagation()
  try {
    return await ratePage({ pageId, value: vote })
  } catch (e) {
    showErrorModal(e.error || t('common.server-unreachable'))
    return undefined
  }
}

function updateRating(number: HTMLElement, votes: HTMLElement, popularity: HTMLElement, control: HTMLElement, votesData: Pick<ModuleRateResponse, 'rating' | 'voteCount' | 'popularity'>) {
  number.textContent = votesData.voteCount ? sprintf('%.1f', votesData.rating) : '—'
  votes.textContent = sprintf('%d', votesData.voteCount)
  popularity.textContent = sprintf('%d', votesData.popularity)
  control.style.width = `${Math.floor(votesData.rating * 20)}%`
}

export function makeStarsRateModule(node: HTMLElement) {
  if (node.hasAttribute('data-rating-managed') || (node as any)._rateStars) {
    return
  }
  ;(node as any)._rateStars = true

  const pageId = node.dataset.pageId!

  const number: HTMLElement = node.querySelector('.w-stars-rate-rating .w-stars-rate-number')!
  const votes: HTMLElement = node.querySelector('.w-stars-rate-votes .w-stars-rate-number')!
  const popularity: HTMLElement = node.querySelector('.w-stars-rate-votes .w-stars-rate-popularity')!
  const rateWrapper: HTMLElement = node.querySelector('.w-stars-rate-stars-wrapper')!
  const control: HTMLElement = rateWrapper.querySelector('.w-stars-rate-stars-view')!
  const cancel: HTMLElement = node.querySelector('.w-stars-rate-cancel')!

  let originalRateWidth = control.style.width
  let rateWith: number | null = null

  const confirm = (values: Pick<ModuleRateResponse, 'rating' | 'voteCount' | 'popularity'>, ownVote?: number | null) => {
    updateRating(number, votes, popularity, control, values)
    originalRateWidth = control.style.width
    if (ownVote !== undefined) control.style.setProperty('--rated-var', ownVote === null ? '#000000' : '#f0ac00')
  }
  bindInlineRating(node, values => {
    if (values.mode === 'stars') confirm(values, values.ownVote)
  })
  // The stars remain visible as a read-only illustration of the score.
  if (!allowInlineRating(node, [cancel])) {
    rateWrapper.style.cursor = 'default'
    return
  }

  const callback = function (votesData?: ModuleRateResponse) {
    if (!votesData) return
    confirm(votesData)
    notifyInlineRatingChange(pageId)
  }

  rateWrapper.addEventListener('mousemove', e => {
    const rect = rateWrapper.getBoundingClientRect()
    const total = rect.width
    const offset = e.clientX - rect.x
    const value = Math.round((offset / total) * 10) / 2
    control.style.width = `${Math.floor(value * 20)}%`
    rateWith = value
  })

  rateWrapper.addEventListener('mouseout', () => {
    control.style.width = originalRateWidth
  })

  rateWrapper.addEventListener('click', e => onClick(e, pageId, rateWith).then(callback))
  cancel.addEventListener('click', e => onClick(e, pageId, null).then(callback))
}
