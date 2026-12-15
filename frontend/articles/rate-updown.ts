import { t } from '~util/i18n'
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

function updateRating(element: HTMLElement, votesData: Pick<ModuleRateResponse, 'rating'>) {
  let rating = String(votesData.rating)
  if (votesData.rating >= 0) {
    rating = '+' + rating
  }
  element.innerText = rating
}

export function makeUpDownRateModule(node: HTMLElement) {
  if (node.hasAttribute('data-rating-managed') || (node as any)._rate) {
    return
  }
  ;(node as any)._rate = true

  const pageId = node.dataset.pageId!

  const number: HTMLElement = node.querySelector('.number')!
  const rateup: HTMLElement = node.querySelector('.rateup a')!
  const ratedown: HTMLElement = node.querySelector('.ratedown a')!
  const cancel: HTMLElement = node.querySelector('.cancel a')!

  bindInlineRating(node, values => {
    if (values.mode === 'updown') updateRating(number, values)
  })
  if (!allowInlineRating(node, [rateup.parentElement!, ratedown.parentElement!, cancel.parentElement!])) return

  const callback = function (votesData?: ModuleRateResponse) {
    if (!votesData) return
    updateRating(number, votesData)
    notifyInlineRatingChange(pageId)
  }

  rateup.addEventListener('click', e => onClick(e, pageId, 1).then(callback))
  ratedown.addEventListener('click', e => onClick(e, pageId, -1).then(callback))
  cancel.addEventListener('click', e => onClick(e, pageId, null).then(callback))
}
