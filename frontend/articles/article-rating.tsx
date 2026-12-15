import { t } from '~util/i18n'
import * as React from 'react'
import { useEffect, useState } from 'react'
import { sprintf } from 'sprintf-js'
import styled from 'styled-components'
import { ModuleRateVote } from '../api/rate'
import { usePageRating } from './article-rating-model'
import formatDate from '../util/date-format'
import Loader from '../util/loader'
import UserView from '../util/user-view'
import WikidotModal from '../util/wikidot-modal'

interface Props {
  model: ReturnType<typeof usePageRating>
  canRate: boolean
  isAnonymous: boolean
  canResetVotes: boolean
  onClose: () => void
}

const ratingPaths = {
  plus: 'M4 10h12M10 4v12',
  minus: 'M4 10h12',
  cross: 'M5 5l10 10M15 5L5 15',
}

function RatingIcon({ mark, size = 16, label }: { mark: keyof typeof ratingPaths; size?: number; label?: string }) {
  return (
    <svg
      className="mw-rating-icon"
      viewBox="0 0 20 20"
      width={size}
      height={size}
      fill="none"
      stroke="currentColor"
      strokeWidth="2.25"
      strokeLinecap="round"
      focusable="false"
      role={label ? 'img' : undefined}
      aria-label={label}
      aria-hidden={label ? undefined : true}
    >
      <path d={ratingPaths[mark]} />
    </svg>
  )
}

function VoteMark({ value }: { value: number }) {
  if (value === 0) return <span aria-label={t('articles.rating.neutral')}>0</span>
  const positive = value > 0
  return (
    <RatingIcon
      mark={positive ? 'plus' : 'minus'}
      size={12}
      label={positive ? t('articles.rating.like') : t('articles.rating.dislike')}
    />
  )
}

const Styles = styled.div<{ loading?: boolean }>`
  .mw-rating-icon {
    flex: none;
    vertical-align: middle;
    pointer-events: none;
  }
  #who-rated-page-area.loading {
    position: relative;
    min-height: calc(32px + 16px + 16px);
    .loader {
      position: absolute;
      left: 0;
      right: 0;
      top: 0;
      z-index: 1;
    }
  }
  .admin-vote-date {
    font-size: 90%;
    font-style: italic;
    opacity: 0.5;
  }
  .w-rating-clear-rating-button {
    width: 100%;
  }
  .article-rating-widgets-area {
    display: flex;
    flex-wrap: wrap;
    column-gap: 25px;
  }
  .w-rate-dist {
    font-family: sans-serif;
    overflow-wrap: normal;
    font-weight: bold;
    max-width: 100%;
  }
  .w-rate-row {
    display: grid;
    align-items: center;
    grid-template-columns: max-content max-content max-content;
  }
  .w-rate-bar {
    width: 236px;
    height: 10px;
    border-radius: 5px;
    background-color: #eee;
  }
  .w-bar-fill {
    height: 100%;
    border-radius: inherit;
    background-color: #000000;
  }
  .w-rate-num {
    width: 25px;
  }
  .w-rate-stat {
    display: grid;
    grid-template-columns: auto auto;
  }
  .w-v-count {
    padding: 0 5px;
    width: 25px;
  }
  .w-afterstar {
    &:after {
      font-family: 'Font Awesome 5 Free';
      content: '\f005';
      font-weight: 600;
      color: #f0ac00;
    }
  }
`

const noVotes: ModuleRateVote[] = []

const ArticleRating: React.FC<Props> = ({ model, canRate, isAnonymous, canResetVotes, onClose }) => {
  const { snapshot, failure, loading, saving, save, reload } = model
  const { mode, rating, voteCount, popularity, ownVote, votes } = snapshot
  const [deleting, setDeleting] = useState(false)
  const [stars, setStars] = useState(ownVote ?? 3)
  useEffect(() => setStars(ownVote ?? 3), [ownVote])

  const upDownButtons = () => (
    <div className="w-rate-module page-rate-widget-box" data-rating-managed="true">
      <span className="rate-points">
        {t('articles.rating.updown-label')}<span className="number prw54353" aria-live="polite">{sprintf('%+d', rating)}</span>
      </span>
      {canRate && (
        <>
          <span className="rateup">
            <button type="button" aria-label={t('articles.rating.like')} title={t('articles.rating.like')}
              aria-pressed={ownVote === 1} aria-disabled={saving} onClick={() => void save(1)}>
              <RatingIcon mark="plus" />
            </button>
          </span>
          <span className="ratedown">
            <button type="button" aria-label={t('articles.rating.dislike')} title={t('articles.rating.dislike')}
              aria-pressed={ownVote === -1} aria-disabled={saving} onClick={() => void save(-1)}>
              <RatingIcon mark="minus" />
            </button>
          </span>
          <span className="cancel">
            <button type="button" aria-label={t('articles.rating.cancel-vote')} title={t('articles.rating.cancel-vote')}
              aria-disabled={saving || ownVote === null} onClick={() => { if (ownVote !== null) void save(null) }}>
              <RatingIcon mark="cross" />
            </button>
          </span>
        </>
      )}
    </div>
  )

  const starControls = () => (
    <div className="mw-rating-stars">
      <div className="w-stars-rate-module" data-rating-managed="true">
        <div className="w-stars-rate-rating">
          {t('articles.rating.stars-label')}
          <span className="w-stars-rate-number" aria-live="polite">{voteCount ? sprintf('%.1f', rating) : '—'}</span>
        </div>
        <div className="w-stars-rate-votes">
          <span className="w-stars-rate-number" title={t('articles.rating.votes-title')}>{voteCount}</span> /{' '}
          <span className="w-stars-rate-popularity" title={t('articles.rating.popularity-title')}>{popularity}</span>%
        </div>
      </div>
      {canRate && (
        <form className="mw-rating-choice" onSubmit={e => { e.preventDefault(); void save(stars) }}>
          <label>
            {t('articles.rating.choose-stars')}
            <select value={stars} onChange={e => setStars(Number(e.currentTarget.value))} disabled={saving}>
              {Array.from({ length: 11 }, (_, index) => {
                const value = index / 2
                return <option value={String(value)} key={value}>{sprintf('%.1f', value)}</option>
              })}
            </select>
          </label>
          <button type="submit" aria-disabled={saving}>{t('articles.rating.submit-stars')}</button>
          <button type="button" aria-label={t('articles.rating.cancel-vote')} title={t('articles.rating.cancel-vote')}
            aria-disabled={saving || ownVote === null} onClick={() => { if (ownVote !== null) void save(null) }}>
            <RatingIcon mark="cross" />
          </button>
        </form>
      )}
    </div>
  )

  function renderDistribution() {
    if (!votes || mode === 'disabled') return null
    const stars = mode === 'stars'
    const levels = stars ? [5, 4, 3, 2, 1, 0] : [1, -1]
    const counts = new Map(levels.map(value => [value, 0]))
    for (const vote of votes) {
      if (!stars) {
        const sign = Math.sign(vote.value)
        counts.set(sign, (counts.get(sign) ?? 0) + 1)
      } else {
        const lower = Math.floor(vote.value)
        const fraction = vote.value - lower
        if (counts.has(lower)) counts.set(lower, counts.get(lower)! + (1 - fraction))
        if (fraction && counts.has(lower + 1)) counts.set(lower + 1, counts.get(lower + 1)! + fraction)
      }
    }
    if (!stars && counts.get(0)) levels.push(0)
    const max = Math.max(...counts.values())
    return (
      <div className="w-rate-dist">
        {levels.map(level => {
          const count = counts.get(level) ?? 0
          const percent = votes.length ? Math.round(count * 100 / votes.length) : 0
          const fill = stars && max ? count * 100 / max : percent
          return (
            <div className="w-rate-row" key={level}>
              <div className={stars ? 'w-rate-num w-afterstar' : 'w-rate-num'}>{stars ? level : <VoteMark value={level} />}</div>
              <div className="w-rate-bar"><div className="w-bar-fill" style={{ width: `${fill}%` }} /></div>
              <div className="w-rate-stat">
                {!stars && <div className="w-v-count">{votes.length ? count : '—'}</div>}
                <div>{votes.length ? `${percent}%` : '—'}</div>
              </div>
            </div>
          )
        })}
      </div>
    )
  }

  function displayVoteGroups() {
    const groups = new Map<string, { name: string; index: number; votes: ModuleRateVote[] }>()
    const others: ModuleRateVote[] = []
    for (const vote of votes ?? noVotes) {
      if (!vote.visualGroup) {
        others.push(vote)
      } else if (groups.has(vote.visualGroup)) {
        groups.get(vote.visualGroup)!.votes.push(vote)
      } else {
        groups.set(vote.visualGroup, { name: vote.visualGroup, index: vote.visualGroupIndex ?? 0, votes: [vote] })
      }
    }
    const ordered = Array.from(groups.values()).sort((a, b) => a.index - b.index || a.name.localeCompare(b.name))
    if (others.length) ordered.push({ name: t('articles.rating.other-voters'), index: -1, votes: others })
    return ordered.map((group, index) => {
      const total = group.votes.reduce((sum, vote) => sum + vote.value, 0)
      return (
        <React.Fragment key={index}>
          <h2>{group.name} ({mode === 'stars' ? sprintf('%.1f', total / group.votes.length) : total})</h2>
          {group.votes.map((vote, i) => (
            <React.Fragment key={vote.user.id ?? i}>
              <UserView data={vote.user} />
              &nbsp;{mode === 'stars' ? sprintf('%.1f', vote.value) : <VoteMark value={vote.value} />}
              {vote.date && (
                <span className="admin-vote-date">
                  &nbsp;({vote.date === 'migrated' ? t('articles.rating.migrated') : formatDate(new Date(vote.date))})
                </span>
              )}
              <br />
            </React.Fragment>
          ))}
        </React.Fragment>
      )
    })
  }

  return (
    <Styles>
      {deleting && (
        <WikidotModal
          buttons={[
            { title: t('articles.rating.reset-cancel'), onClick: () => setDeleting(false) },
            { title: t('articles.rating.reset-confirm'), onClick: () => { setDeleting(false); void save(null, true) } },
          ]}
        >
          <h1>{t('articles.rating.reset-title')}</h1>
          <p>{t('articles.rating.reset-note')}</p>
        </WikidotModal>
      )}
      <a className="action-area-close btn btn-danger" href="#" onClick={e => { e.preventDefault(); e.stopPropagation(); onClose() }}>
        <RatingIcon mark="cross" size={14} />
        {t('articles.rating.close')}
      </a>
      <h1>{t('articles.rating.title')}</h1>
      {mode !== 'disabled' && (
        <div className="article-rating-widgets-area" role="group" aria-label={t('articles.rating.rate-label')} aria-busy={saving}>
          <div>
            {mode === 'updown' ? upDownButtons() : starControls()}
            {canResetVotes && (
              <button className="w-rating-clear-rating-button" type="button" aria-disabled={saving || !voteCount}
                onClick={() => { if (!saving && voteCount) setDeleting(true) }}>
                {t('articles.rating.reset')}
              </button>
            )}
          </div>
          {renderDistribution()}
        </div>
      )}
      {mode !== 'disabled' && !canRate && (
        <p className="mw-rating-note">
          {isAnonymous ? <a href={`/-/login?to=${encodeURIComponent(window.location.href)}`}>{t('articles.rating.login')}</a>
            : t('articles.rating.read-only')}
        </p>
      )}
      {mode === 'disabled' && <p className="mw-rating-note">{t('articles.rating.disabled')}</p>}
      {saving && <p className="mw-rating-note" role="status">{t('articles.rating.saving')}</p>}
      {failure && (
        <div className="mw-rating-note" role="alert">
          <span>{failure.message}</span>{' '}
          <button type="button" className="w-rating-clear-rating-button" disabled={saving || loading} onClick={reload}>
            {t('articles.rating.reload')}
          </button>
        </div>
      )}
      <div id="who-rated-page-area" className={loading && !votes ? 'loading' : undefined} aria-busy={loading}>
        {loading && !votes && <Loader className="loader" />}
        {displayVoteGroups()}
      </div>
    </Styles>
  )
}

export default ArticleRating
