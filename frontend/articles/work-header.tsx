import React, { useCallback, useEffect, useState } from 'react'
import ReactDOM from 'react-dom'
import { t } from '~util/i18n'
import {
  Chapter,
  SeriesInfo,
  SandboxState,
  SeriesPage,
  WORK_KINDS,
  WORK_STATUSES,
  WorkKind,
  WorkPage,
  WorkStatus,
  changeWorks,
  getSeries,
  getUniverse,
  getWorkPage,
} from '../api/works'

interface Props {
  pageId: string
  // Where the previous/next chapter links go, after the page text.
  footer: HTMLElement | null
}

function errorText(e: unknown) {
  return e instanceof Error && e.message ? e.message : t('works.failed')
}

// WorkHeader sits above a page's text. A work shows its universe, length and
// serial place; a plain page inside a universe offers its editors to make it a
// work; any other page draws nothing.
export default function WorkHeader({ pageId, footer }: Props) {
  const [page, setPage] = useState<WorkPage | null>(null)
  const [editing, setEditing] = useState(false)
  const [showChapters, setShowChapters] = useState(false)

  const load = useCallback(() => {
    getWorkPage(pageId).then(setPage, () => setPage(null))
  }, [pageId])
  useEffect(load, [load])

  if (page?.sandbox) return <SandboxBar articleId={page.articleId} state={page.sandbox} reload={load} />
  if (!page || page.eligible === false || !page.universe) return null
  const { universe, work, series } = page

  if (!work) {
    if (!page.canEdit) return null
    return (
      <div className="w-work-header is-plain">
        <a className="w-work-universe" href={`${universe.url}/-/works`}>{t('works.universe')} · {universe.title}</a>
        {editing ? (
          <WorkEditor page={page} onDone={changed => { setEditing(false); if (changed) load() }} />
        ) : (
          <button type="button" className="w-work-action" onClick={() => setEditing(true)}>{t('works.make-work')}</button>
        )}
      </div>
    )
  }

  return (
    <>
      <div className={`w-work-header is-${work.status}`}>
        <div className="w-work-line">
          <a className="w-work-universe" href={`${universe.url}/-/works`}>{t('works.universe')} · {universe.title}</a>
          <span className="w-work-chip">{t(`works.kind.${work.kind}`)}</span>
          {work.status !== 'published' && <span className="w-work-chip is-status">{t(`works.status.${work.status}`)}</span>}
          <span className="w-work-meta">{t('works.length', { words: work.words.toLocaleString(), minutes: Math.max(work.minutes, 1) })}</span>
          {page.canEdit && !editing && (
            <button type="button" className="w-work-action" onClick={() => setEditing(true)}>{t('works.settings')}</button>
          )}
        </div>
        {work.warnings.length > 0 && (
          <div className="w-work-warnings" role="note">
            <strong>{t('works.warnings')}</strong> {work.warnings.join(' · ')}
          </div>
        )}
        {work.summary && <p className="w-work-summary">{work.summary}</p>}
        {series && (
          <div className="w-work-series">
            <span>
              {series.readerAvailable ? (
                <a href={`/-/works/series/${series.info.id}`}>{t('works.series-place', { title: series.info.title, n: series.position, total: series.chapters })}</a>
              ) : t('works.series-place', { title: series.info.title, n: series.position, total: series.chapters })}
              {series.info.status !== 'ongoing' && <span className="w-work-chip">{t(`works.series-status.${series.info.status}`)}</span>}
            </span>
            <button type="button" className="w-work-action" aria-expanded={showChapters} onClick={() => setShowChapters(!showChapters)}>
              {showChapters ? t('works.hide-chapters') : t('works.chapters')}
            </button>
          </div>
        )}
        {series && showChapters && <ChapterList seriesId={series.info.id} current={pageId} />}
        {editing && <WorkEditor page={page} onDone={changed => { setEditing(false); if (changed) load() }} />}
      </div>
      {series && footer && (series.prev || series.next) && ReactDOM.createPortal(<ChapterNav prev={series.prev} next={series.next} />, footer)}
    </>
  )
}

function ChapterNav({ prev, next }: { prev: Chapter | null; next: Chapter | null }) {
  return (
    <nav className="w-work-nav" aria-label={t('works.chapter-nav')}>
      {prev ? (
        <a className="w-work-nav-link is-prev" href={prev.url} rel="prev">
          <small>{t('works.prev')}</small>
          <span>{prev.title}</span>
        </a>
      ) : <span />}
      {next ? (
        <a className="w-work-nav-link is-next" href={next.url} rel="next">
          <small>{t('works.next')}</small>
          <span>{next.title}</span>
        </a>
      ) : <span />}
    </nav>
  )
}

function ChapterList({ seriesId, current }: { seriesId: number; current: string }) {
  const [data, setData] = useState<SeriesPage | null>(null)
  const [error, setError] = useState('')
  useEffect(() => {
    getSeries(seriesId).then(setData, e => setError(errorText(e)))
  }, [seriesId])
  if (error) return <p className="w-work-error">{error}</p>
  if (!data) return <p className="w-work-loading">{t('works.loading')}</p>

  const toggleFollow = async () => {
    try {
      await changeWorks({ action: 'followSeries', id: seriesId, on: !data.following })
      setData({ ...data, following: !data.following, followers: data.followers + (data.following ? -1 : 1) })
    } catch (e) {
      setError(errorText(e))
    }
  }

  return (
    <div className="w-work-chapters">
      <div className="w-work-chapters-head">
        <span>{t('works.series-total', { n: data.chapters.length, words: data.words.toLocaleString() })}</span>
        <button type="button" className="w-work-action" aria-pressed={data.following} onClick={toggleFollow}>
          {data.following ? t('works.unfollow') : t('works.follow')} · {data.followers}
        </button>
      </div>
      <ol>
        {data.chapters.map(c => (
          <li key={c.pageId} className={c.pageId === current ? 'is-current' : undefined}>
            <a href={c.url} aria-current={c.pageId === current ? 'page' : undefined}>{c.title}</a>
            {c.status !== 'published' && <span className="w-work-chip is-status">{t(`works.status.${c.status}`)}</span>}
            <span className="w-work-meta">{t('works.words', { words: c.words.toLocaleString() })}</span>
          </li>
        ))}
      </ol>
    </div>
  )
}

const NEW_SERIES = -1

function WorkEditor({ page, onDone }: { page: WorkPage; onDone: (changed: boolean) => void }) {
  const work = page.work
  const [kind, setKind] = useState<WorkKind>(work?.kind ?? 'story')
  const [status, setStatus] = useState<WorkStatus>(work?.status ?? 'draft')
  const [summary, setSummary] = useState(work?.summary ?? '')
  const [warnings, setWarnings] = useState((work?.warnings ?? []).join('，'))
  const [serials, setSerials] = useState<SeriesInfo[]>([])
  const [canCreateSeries, setCanCreateSeries] = useState(false)
  const current = page.series?.info.id ?? 0
  const [seriesId, setSeriesId] = useState(current)
  const [newTitle, setNewTitle] = useState('')
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')

  useEffect(() => {
    if (!page.universe) return
    getUniverse().then(u => {
      setSerials(u.series.filter(s => s.canManage || s.id === current))
      setCanCreateSeries(u.canCreateSeries)
    }, () => {})
  }, [page.universe?.id])

  const save = async (e: React.FormEvent) => {
    e.preventDefault()
    setBusy(true)
    setError('')
    try {
      await changeWorks({
        action: 'saveWork', articleId: page.articleId, kind, status, summary,
        warnings: warnings.split(/[,，、;；]/).map(s => s.trim()).filter(Boolean),
      })
      if (seriesId !== current) {
        if (current) await moveOut(current)
        let target = seriesId
        if (target === NEW_SERIES) {
          target = (await changeWorks({ action: 'createSeries', title: newTitle.trim() })).id
        }
        if (target > 0) {
          const s = await getSeries(target)
          await changeWorks({ action: 'setChapters', id: target, chapters: [...s.chapters.map(c => c.articleId), page.articleId] })
        }
      }
      onDone(true)
    } catch (e) {
      setError(errorText(e))
      setBusy(false)
    }
  }

  const moveOut = async (id: number) => {
    const s = await getSeries(id)
    await changeWorks({ action: 'setChapters', id, chapters: s.chapters.map(c => c.articleId).filter(a => a !== page.articleId) })
  }

  return (
    <form className="w-work-editor" onSubmit={save}>
      <label>
        <span>{t('works.f-kind')}</span>
        <select value={kind} onChange={e => setKind(e.target.value as WorkKind)}>
          {WORK_KINDS.map(k => <option key={k} value={k}>{t(`works.kind.${k}`)}</option>)}
        </select>
      </label>
      <label>
        <span>{t('works.f-status')}</span>
        <select value={status} onChange={e => setStatus(e.target.value as WorkStatus)}>
          {WORK_STATUSES.map(s => <option key={s} value={s}>{t(`works.status.${s}`)}</option>)}
        </select>
      </label>
      <label className="is-wide">
        <span>{t('works.f-summary')}</span>
        <textarea rows={3} maxLength={2000} value={summary} onChange={e => setSummary(e.target.value)} />
      </label>
      <label className="is-wide">
        <span>{t('works.f-warnings')}</span>
        <input type="text" value={warnings} placeholder={t('works.h-warnings')} onChange={e => setWarnings(e.target.value)} />
      </label>
      <label className="is-wide">
        <span>{t('works.f-series')}</span>
        <select value={seriesId} onChange={e => setSeriesId(Number(e.target.value))}>
          <option value={0}>{t('works.no-series')}</option>
          {serials.map(s => <option key={s.id} value={s.id}>{s.title}</option>)}
          {canCreateSeries && <option value={NEW_SERIES}>{t('works.new-series')}</option>}
        </select>
      </label>
      {seriesId === NEW_SERIES && (
        <label className="is-wide">
          <span>{t('works.f-series-title')}</span>
          <input type="text" required maxLength={80} value={newTitle} onChange={e => setNewTitle(e.target.value)} />
        </label>
      )}
      {error && <p className="w-work-error is-wide">{error}</p>}
      <div className="w-work-editor-actions is-wide">
        <button type="submit" className="btn btn-primary" disabled={busy}>{t('works.save')}</button>
        <button type="button" className="btn" disabled={busy} onClick={() => onDone(false)}>{t('works.cancel')}</button>
      </div>
    </form>
  )
}

// On the sandbox site a page belongs to whoever's name is its category. The
// owner sees whether it is private or public, flips it, and sees their quota.
function SandboxBar({ articleId, state, reload }: { articleId: number; state: SandboxState; reload: () => void }) {
  const [busy, setBusy] = useState(false)
  if (!state.canToggle && state.public) return null
  const flip = async () => {
    setBusy(true)
    try {
      await changeWorks({ action: 'setSandboxPublic', articleId, on: !state.public })
      reload()
    } finally {
      setBusy(false)
    }
  }
  return (
    <div className="w-sandbox-bar" data-public={state.public}>
      <span className="w-sandbox-state">
        <i className={state.public ? 'fas fa-globe' : 'fas fa-lock'} aria-hidden="true" />
        {t(state.public ? 'sandbox.public' : 'sandbox.private')}
      </span>
      {state.limit !== undefined && <span className="w-sandbox-quota">{t('sandbox.quota', { used: state.used ?? 0, limit: state.limit })}</span>}
      {state.canToggle && (
        <button type="button" className="w-sandbox-flip" onClick={flip} disabled={busy}>
          {t(state.public ? 'sandbox.make_private' : 'sandbox.make_public')}
        </button>
      )}
    </div>
  )
}
