import React, { useEffect, useMemo, useState } from 'react'
import { t } from '~util/i18n'
import { AuthorPage, changeWorks, getAuthor } from '../api/works'

// AuthorWorks is the works tab of a profile: every work the reader may see,
// newest first, filterable by universe, with a follow button.
export default function AuthorWorks({ userId, signedIn }: { userId: number; signedIn: boolean }) {
  const [data, setData] = useState<AuthorPage | null>(null)
  const [error, setError] = useState('')
  const [universe, setUniverse] = useState(0)

  useEffect(() => {
    getAuthor(userId).then(setData, () => setError(t('works.failed')))
  }, [userId])

  const universes = useMemo(() => {
    const seen = new Map<number, { name: string; n: number }>()
    data?.works.forEach(w => seen.set(w.universeId, { name: w.universe, n: (seen.get(w.universeId)?.n ?? 0) + 1 }))
    return [...seen.entries()]
  }, [data])

  if (error) return <p className="w-work-error">{error}</p>
  if (!data) return <p className="stamp">{t('works.loading')}</p>

  const follow = async () => {
    try {
      await changeWorks({ action: 'followAuthor', id: userId, on: !data.following })
      setData({ ...data, following: !data.following, followers: data.followers + (data.following ? -1 : 1) })
    } catch {
      setError(t('works.failed'))
    }
  }
  const shown = universe ? data.works.filter(w => w.universeId === universe) : data.works

  return (
    <div className="w-author-works-body">
      <div className="w-work-chapters-head">
        <span>{t('works.author-total', { n: data.works.length, words: data.words.toLocaleString(), followers: data.followers })}</span>
        {signedIn && !data.self && (
          <button type="button" className="w-work-action" aria-pressed={data.following} onClick={follow}>
            {data.following ? t('works.author-following') : t('works.author-follow')}
          </button>
        )}
      </div>
      {universes.length > 1 && (
        <div className="w-author-universes" role="group" aria-label={t('works.universe')}>
          <button type="button" className="w-work-action" aria-pressed={universe === 0} onClick={() => setUniverse(0)}>{t('works.all-universes')}</button>
          {universes.map(([id, { name, n }]) => (
            <button key={id} type="button" className="w-work-action" aria-pressed={universe === id} onClick={() => setUniverse(id)}>
              {name} · {n}
            </button>
          ))}
        </div>
      )}
      {shown.length === 0 ? (
        <p className="stamp">{t('works.author-none')}</p>
      ) : (
        <ul className="w-author-work-list">
          {shown.map(w => (
            <li key={w.pageId}>
              <a href={w.url} className="w-author-work-title">{w.title}</a>
              <span className="w-work-chip">{t(`works.kind.${w.kind}`)}</span>
              {w.status !== 'published' && <span className="w-work-chip is-status">{t(`works.status.${w.status}`)}</span>}
              <div className="w-work-meta">
                {w.universe} · {t('works.words', { words: w.words.toLocaleString() })}
                {w.rating !== 0 && <> · {t('works.rating', { n: w.rating })}</>}
              </div>
              {w.summary && <p className="w-work-summary">{w.summary}</p>}
            </li>
          ))}
        </ul>
      )}
    </div>
  )
}
