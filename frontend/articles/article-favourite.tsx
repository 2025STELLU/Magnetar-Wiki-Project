import * as React from 'react'
import { useEffect, useRef, useState } from 'react'
import { t } from '~util/i18n'
import {
  FavouriteFolder,
  FavouriteState,
  favouriteArticle,
  fetchFavouriteState,
  getFavourites,
  unfavouriteArticle,
  updateFavourite,
} from '../api/favourites'

type Star = Pick<FavouriteState, 'favourites' | 'favourited'> & Partial<Pick<FavouriteState, 'articleId' | 'folderId'>>

// Keep confirmed state outside the panel so switching tools mid-request
// never resets the count or permits a second, overlapping write.
export function usePageFavourite(pageId: string, active: boolean, initial: Star) {
  const [star, setStar] = useState(initial)
  const [folders, setFolders] = useState<FavouriteFolder[]>()
  const [error, setError] = useState('')
  const [saving, setSaving] = useState(false)
  const [loading, setLoading] = useState(false)
  const [guest, setGuest] = useState(false)
  const [retry, setRetry] = useState(0)
  const writing = useRef(false)

  useEffect(() => {
    if (!active || writing.current) return
    const controller = new AbortController()
    const { signal } = controller
    setError('')
    setLoading(true)
    setFolders(undefined)
    Promise.all([fetchFavouriteState(pageId), getFavourites(1, undefined, '', signal)])
      .then(([state, list]) => {
        if (signal.aborted) return
        setGuest(false)
        setStar(state)
        setFolders(list.folders)
      })
      .catch(err => {
        if (signal.aborted) return
        if (err.status === 403 || err.status === 401) setGuest(true)
        else setError(err.error || t('articles.favourite.failed'))
      })
      .finally(() => {
        if (!signal.aborted) setLoading(false)
      })
    return () => controller.abort()
  }, [active, pageId, retry])

  const write = async (action: () => Promise<void>) => {
    if (writing.current || loading || guest || !folders) return
    writing.current = true
    setSaving(true)
    setError('')
    try {
      await action()
    } catch (err: any) {
      setError(err.error || t('articles.favourite.failed'))
    } finally {
      writing.current = false
      setSaving(false)
    }
  }
  const toggle = () =>
    write(async () => {
      setStar(await (star.favourited ? unfavouriteArticle(pageId) : favouriteArticle(pageId)))
    })
  const move = async (folderId: number) => {
    if (!star.articleId || !star.favourited) return
    await updateFavourite({ action: 'move', articleId: star.articleId, folderId })
    setStar({ ...star, folderId: folderId || null })
  }
  const create = (name: string, onCreated: () => void) =>
    write(async () => {
      const { folderId } = await updateFavourite({ action: 'create', name })
      setFolders(previous => [...(previous ?? []), { id: folderId, name, count: 0 }])
      onCreated()
      try {
        await move(folderId)
      } catch {
        setError(t('articles.favourite.move-failed'))
      }
    })
  return {
    star,
    saving,
    loading,
    error,
    guest,
    folders,
    toggle,
    create,
    move: (folderId: number) => write(() => move(folderId)),
    reload: () => setRetry(n => n + 1),
  }
}

interface Props {
  model: ReturnType<typeof usePageFavourite>
  onClose: () => void
}

const ArticleFavourite: React.FC<Props> = ({ model, onClose }) => {
  const { star, saving, loading, error, guest, folders, toggle, create, move, reload } = model
  const [name, setName] = useState('')
  const [creating, setCreating] = useState(false)
  const newButton = useRef<HTMLButtonElement>(null)
  const finishCreating = () => {
    setCreating(false)
    setName('')
    newButton.current?.focus()
  }
  const busy = saving || loading
  const trimmed = name.trim()
  const invalid = !trimmed || Array.from(trimmed).length > 40
  return (
    <div className="mw-page-favourite">
      <button className="action-area-close btn btn-danger" type="button" onClick={onClose}>
        {t('articles.favourite.close')}
      </button>
      <h1>{t('articles.favourite.title')}</h1>
      <div className="mw-fav-controls" aria-busy={busy}>
        {guest ? (
          <a href={`/-/login?to=${encodeURIComponent(window.location.href)}`}>{t('articles.favourite.login')}</a>
        ) : (
          <button
            className="w-favourite-star"
            type="button"
            aria-pressed={star.favourited}
            disabled={busy || !folders}
            onClick={() => {
              setCreating(false)
              toggle()
            }}
          >
            <svg
              viewBox="0 0 24 24"
              width="17"
              height="17"
              aria-hidden="true"
              fill={star.favourited ? 'currentColor' : 'none'}
              stroke="currentColor"
              strokeWidth="1.8"
              strokeLinejoin="round"
            >
              <path d="m12 2 3 6.4 7 1-5 4.9 1.2 7-6.2-3.4-6.2 3.4 1.2-7-5-4.9 7-1Z" />
            </svg>
            {t(star.favourited ? 'favourites.remove' : 'articles.favourite.add')}
          </button>
        )}
        <span className="w-favourite-count" role="status">
          {t('articles.favourite.count', { count: star.favourites })}
        </span>
        {!guest && (
          <a className="mw-fav-library" href="/-/favourites">
            {t('favourites.title')} <span aria-hidden="true">↗</span>
          </a>
        )}
      </div>
      {!guest && star.favourited && folders && (
        <div className="mw-fav-file">
          <label htmlFor="favourite-folder">{t('articles.favourite.folder')}</label>
          <select id="favourite-folder" value={star.folderId ?? 0} disabled={busy} onChange={e => move(Number(e.currentTarget.value))}>
            <option value="0">{t('favourites.unfiled')}</option>
            {folders.map(folder => (
              <option key={folder.id} value={folder.id}>
                {folder.name}
              </option>
            ))}
          </select>
          <button
            ref={newButton}
            data-favourite-new
            type="button"
            aria-expanded={creating}
            disabled={busy}
            onClick={() => (creating ? finishCreating() : setCreating(true))}
          >
            {t(creating ? 'favourites.cancel' : 'articles.favourite.new')}
          </button>
          {creating && (
            <form
              onSubmit={e => {
                e.preventDefault()
                if (!invalid) create(trimmed, finishCreating)
              }}
            >
              <input
                id="favourite-new-name"
                autoFocus
                autoComplete="off"
                disabled={busy}
                aria-label={t('articles.favourite.name')}
                placeholder={t('articles.favourite.name')}
                value={name}
                onChange={e => setName(e.target.value)}
                onKeyDown={e => {
                  if (!e.nativeEvent.isComposing && e.key === 'Escape') finishCreating()
                }}
              />
              <button type="submit" disabled={busy || invalid}>
                {t('articles.favourite.create')}
              </button>
            </form>
          )}
        </div>
      )}
      {error && (
        <div role="alert">
          {error}{' '}
          <button type="button" disabled={busy} onClick={reload}>
            {t('articles.favourite.reload')}
          </button>
        </div>
      )}
      <p className="mw-fav-note">{t('articles.favourite.private')}</p>
    </div>
  )
}

export default ArticleFavourite
