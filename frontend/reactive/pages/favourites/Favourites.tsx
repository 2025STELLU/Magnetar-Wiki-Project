import * as React from 'react'
import { useEffect, useRef, useState } from 'react'
import { useSearchParams } from 'react-router-dom'
import { FavouriteAction, FavouriteEntry, FavouriteFolder, FavouriteListing, getFavourites, updateFavourite } from '~api/favourites'
import { ProfilePage } from '~reactive/containers/page'
import Pager from '~reactive/pages/own-lists/Pager'
import { t } from '~util/i18n'
import { LibrarySurface, Shelf } from './Favourites.styles'

const paths = {
  bookmark: 'M6 4a1 1 0 0 1 1-1h10a1 1 0 0 1 1 1v17l-6-4-6 4z',
  folder: 'M2.5 7V5a1 1 0 0 1 1-1H9l2 2h9a1.5 1.5 0 0 1 1.5 1.5v10a2 2 0 0 1-2 2h-15a2 2 0 0 1-2-2V7zm.5 2h18',
  inbox: 'M3 13l3-9h12l3 9v6H3zM3 13h6l1 3h4l1-3h6',
  add: 'M12 5v14M5 12h14',
  search: 'M17.5 10.5a7 7 0 1 1-14 0 7 7 0 0 1 14 0zm-2 5 5 5',
  edit: 'M4 16 16 4a2.9 2.9 0 0 1 4 4L8 20l-5 1zM14 6l4 4',
  remove: 'M4 7h16M9 7V4h6v3M6 7l1 14h10l1-14M10 11v6M14 11v6',
  close: 'M6 6l12 12M18 6 6 18',
  lock: 'M5 11h14v10H5zM8 11V7a4 4 0 0 1 8 0v4M12 15v2',
  check: 'M4 12l5 5L20 6',
}

const Icon = ({ name }: { name: keyof typeof paths }) => (
  <svg
    aria-hidden="true"
    width="17"
    height="17"
    viewBox="0 0 24 24"
    fill="none"
    stroke="currentColor"
    strokeWidth="1.8"
    strokeLinecap="round"
    strokeLinejoin="round"
  >
    <path d={paths[name]} />
  </svg>
)

type Intent = { action: 'create' } | { action: 'rename' | 'delete'; folder: FavouriteFolder } | { action: 'remove'; entry: FavouriteEntry }

const label = (key: string, vars?: Record<string, string | number>) => t('favourites.' + key, vars)
const message = (e: unknown) => (e instanceof Error && e.message ? e.message : t('common.server-unreachable'))

function ConfirmAction({
  intent,
  saving,
  error,
  onClose,
  onSubmit,
}: {
  intent: Intent
  saving: boolean
  error: string
  onClose: () => void
  onSubmit: (body: FavouriteAction) => void
}) {
  const dialog = useRef<HTMLDialogElement>(null)
  const [name, setName] = useState(intent.action === 'rename' ? intent.folder.name : '')
  const destructive = intent.action === 'delete' || intent.action === 'remove'
  const valid = destructive || (name.trim() && Array.from(name.trim()).length <= 40)

  React.useLayoutEffect(() => {
    const node = dialog.current!
    node.showModal()
    node.querySelector('input')?.select()
    return () => node.close()
  }, [])

  function submit(e: React.FormEvent) {
    e.preventDefault()
    if (saving || !valid) return
    if (intent.action === 'create') onSubmit({ action: 'create', name: name.trim() })
    else if (intent.action === 'rename') onSubmit({ action: 'rename', folderId: intent.folder.id, name: name.trim() })
    else if (intent.action === 'delete') onSubmit({ action: 'delete', folderId: intent.folder.id })
    else if (intent.action === 'remove') onSubmit({ action: 'remove', articleId: intent.entry.articleId })
  }

  return (
    <dialog
      ref={dialog}
      aria-labelledby="shelf-action"
      onCancel={e => {
        e.preventDefault()
        if (!saving) onClose()
      }}
    >
      <form onSubmit={submit}>
        <h2 id="shelf-action">{label(intent.action)}</h2>
        {intent.action === 'delete' ? (
          <p>{label('confirm-delete', { name: intent.folder.name })}</p>
        ) : intent.action === 'remove' ? (
          <p>{label('confirm-remove', { title: intent.entry.title })}</p>
        ) : (
          <label>
            {label('name')}
            <input value={name} required autoComplete="off" onChange={e => setName(e.target.value)} disabled={saving} />
            <small>{Array.from(name.trim()).length} / 40</small>
          </label>
        )}
        {error && <p role="alert">{error}</p>}
        <footer>
          <button type="button" disabled={saving} onClick={onClose}>
            {label('cancel')}
          </button>
          <button disabled={saving || !valid} className={destructive ? 'danger' : 'primary'}>
            {saving ? label('working') : label(destructive ? intent.action : 'save')}
          </button>
        </footer>
      </form>
    </dialog>
  )
}

const Favourites: React.FC = () => {
  const [params, setParams] = useSearchParams()
  const folder = params.get('folderId')
  const folderId = folder !== null && /^\d+$/.test(folder) && Number.isSafeInteger(+folder) ? +folder : undefined
  const [page, setPage] = useState(1)
  const [search, setSearch] = useState('')
  const [query, setQuery] = useState('')
  const [listing, setListing] = useState<FavouriteListing>()
  const [loading, setLoading] = useState(true)
  const [saving, setSaving] = useState(false)
  const [refresh, setRefresh] = useState(0)
  const [error, setError] = useState('')
  const [intent, setIntent] = useState<Intent>()
  const [notice, setNotice] = useState('')
  const [writeError, setWriteError] = useState('')
  const heading = useRef<HTMLHeadingElement>(null)
  const results = useRef<HTMLDivElement>(null)
  const restoreRow = useRef<number | null>(null)

  // A move can remove the current row, and deleting a folder removes its trigger.
  useEffect(() => {
    if (loading || saving || intent || restoreRow.current === null) return
    const index = restoreRow.current
    restoreRow.current = null
    if (document.activeElement !== document.body) return
    const rows = results.current?.querySelectorAll<HTMLSelectElement>('li select')
    const target = rows && rows[Math.min(index, rows.length - 1)]
    ;(target || heading.current)?.focus({ preventScroll: true })
  }, [intent, saving, loading])

  useEffect(() => {
    const timer = setTimeout(() => {
      if (query !== search.trim()) {
        setQuery(search.trim())
        setPage(1)
      }
    }, 240)
    return () => clearTimeout(timer)
  }, [search, query])

  useEffect(() => {
    const ctrl = new AbortController()
    setLoading(true)
    setError('')
    getFavourites(page, folderId, query, ctrl.signal)
      .then(result => {
        if (!ctrl.signal.aborted) setListing(result)
      })
      .catch(err => {
        if (!ctrl.signal.aborted) setError(message(err))
      })
      .finally(() => {
        if (!ctrl.signal.aborted) setLoading(false)
      })
    return () => ctrl.abort()
  }, [page, folderId, query, refresh])

  useEffect(() => {
    if (!notice) return
    const timer = setTimeout(() => setNotice(''), 3600)
    return () => clearTimeout(timer)
  }, [notice])

  const folders = listing?.folders ?? []
  const active = folders.find(f => f.id === folderId)
  const choices = [
    { id: undefined, name: label('all'), count: listing?.allCount ?? 0, icon: 'bookmark' as const },
    { id: 0, name: label('unfiled'), count: listing?.unfiled ?? 0, icon: 'inbox' as const },
    ...folders.map(f => ({ ...f, icon: 'folder' as const })),
  ]
  const title = choices.find(f => f.id === folderId)?.name ?? label('title')

  function choose(id?: number) {
    setPage(1)
    setWriteError('')
    setNotice('')
    setParams(id === undefined ? {} : { folderId: String(id) })
  }

  function open(action: Intent) {
    setNotice('')
    setWriteError('')
    setIntent(action)
  }

  async function mutate(body: FavouriteAction) {
    if (saving) return
    setSaving(true)
    setWriteError('')
    setNotice('')
    try {
      const result = await updateFavourite(body)
      restoreRow.current = 'articleId' in body ? listing?.favourites.findIndex(one => one.articleId === body.articleId) ?? -1 : -1
      setLoading(true)
      setIntent(undefined)
      if (body.action === 'delete' || body.action === 'create') {
        setSearch('')
        setQuery('')
        choose(body.action === 'create' ? result.folderId : undefined)
      }
      if ((body.action === 'remove' || (body.action === 'move' && folderId !== undefined)) && listing?.favourites.length === 1)
        setPage(Math.max(1, listing.page - 1))
      setNotice(label('done-' + body.action))
      setRefresh(n => n + 1)
    } catch (err) {
      if (body.action === 'move') restoreRow.current = listing?.favourites.findIndex(one => one.articleId === body.articleId) ?? -1
      setWriteError(message(err))
    } finally {
      setSaving(false)
    }
  }

  return (
    <ProfilePage crumb={label('crumb')}>
      <LibrarySurface />
      <Shelf>
        <header>
          <div>
            <h1>{label('title')}</h1>
            <small>
              <Icon name="lock" /> {label('privacy')}
            </small>
          </div>
          <button type="button" className="primary" onClick={() => open({ action: 'create' })} disabled={saving}>
            <Icon name="add" />
            {label('create')}
          </button>
        </header>
        <div className="shelf-grid">
          <nav aria-label={label('folders')}>
            {choices.map(({ id, name, count, icon }) => (
              <button type="button" key={id ?? 'all'} aria-pressed={id === folderId} disabled={saving} onClick={() => choose(id)}>
                <Icon name={icon} />
                <span>{name}</span>
                <small>{count}</small>
              </button>
            ))}
          </nav>
          <select
            className="compact-folders"
            aria-label={label('folders')}
            value={folderId ?? ''}
            disabled={saving}
            onChange={e => choose(e.target.value === '' ? undefined : +e.target.value)}
          >
            {choices.map(({ id, name, count }) => (
              <option key={id ?? 'all'} value={id ?? ''}>
                {name} ({count})
              </option>
            ))}
          </select>
          <div className="results" ref={results}>
            <div className="shelf-title">
              <h2 ref={heading} tabIndex={-1}>{title}</h2>
              {active && (
                <>
                  <button type="button" disabled={saving} onClick={() => open({ action: 'rename', folder: active })}>
                    <Icon name="edit" />
                    {label('rename')}
                  </button>
                  <button type="button" disabled={saving} aria-label={label('delete')} onClick={() => open({ action: 'delete', folder: active })}>
                    <Icon name="remove" />
                  </button>
                </>
              )}
            </div>
            <div className="find">
              <Icon name="search" />
              <input
                type="search"
                placeholder={label('search')}
                aria-label={label('search')}
                maxLength={120}
                onChange={e => setSearch(e.target.value)}
                value={search}
              />
            </div>
            {!intent && writeError && <p role="alert">{writeError}</p>}
            <div role="status">
              {notice ? (
                <>
                  <Icon name="check" />
                  {notice}
                </>
              ) : loading ? (
                label('loading')
              ) : (
                !error && listing && label('count', { count: listing.total })
              )}
            </div>
            {error ? (
              <div className="empty">
                <p role="alert">{error}</p>
                <button onClick={() => setRefresh(n => n + 1)}>{label('retry')}</button>
                {folderId !== undefined && <button onClick={() => choose()}>{label('all')}</button>}
              </div>
            ) : (
              listing && (
                <div aria-busy={loading || saving}>
                  {!listing.total ? (
                    <div className="empty">
                      <Icon name={query ? 'search' : 'bookmark'} />
                      <p>{label(query ? 'no-match' : folderId === undefined ? 'empty' : 'empty-folder')}</p>
                      {query ? (
                        <button onClick={() => setSearch('')}>{label('clear')}</button>
                      ) : folderId !== undefined && listing.allCount ? (
                        <button onClick={() => choose()}>{label('organise')}</button>
                      ) : (
                        <a href="/">{label('browse')}</a>
                      )}
                    </div>
                  ) : (
                    <>
                      <ul>
                        {listing.favourites.map(one => (
                          <li key={one.articleId}>
                            <div>
                              <a href={one.url}>{one.title}</a>
                              <small>
                                <span>{one.site}</span>
                                <time dateTime={one.addedAt}>{one.addedAt.slice(0, 10)}</time>
                              </small>
                            </div>
                            <div className="actions">
                              <select
                                disabled={saving || loading}
                                value={one.folderId ?? 0}
                                aria-label={label('move', { title: one.title })}
                                onChange={e => mutate({ action: 'move', articleId: one.articleId, folderId: +e.target.value })}
                              >
                                {choices.slice(1).map(f => (
                                  <option key={f.id} value={f.id}>
                                    {f.name}
                                  </option>
                                ))}
                              </select>
                              <button
                                type="button"
                                disabled={saving || loading}
                                aria-label={label('remove-title', { title: one.title })}
                                onClick={() => open({ action: 'remove', entry: one })}
                              >
                                <Icon name="close" />
                                {label('remove')}
                              </button>
                            </div>
                          </li>
                        ))}
                      </ul>
                      <Pager page={listing.page} pages={listing.pages} onPage={setPage} />
                    </>
                  )}
                </div>
              )
            )}
          </div>
        </div>
        {intent && (
          <ConfirmAction
            intent={intent}
            saving={saving}
            error={writeError}
            onClose={() => {
              setIntent(undefined)
              setWriteError('')
            }}
            onSubmit={mutate}
          />
        )}
      </Shelf>
    </ProfilePage>
  )
}

export default Favourites
