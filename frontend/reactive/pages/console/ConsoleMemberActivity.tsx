import * as React from 'react'
import { useSearchParams } from 'react-router-dom'
import { APIError, wFetch } from '~util/fetch-util'
import { t } from '~util/i18n'
import * as Styled from './Console.styles'

type Kind = 'edits' | 'votes' | 'posts'
type Activity = {
  rows: { title: string; href: string; info?: string; at?: string }[]
  more: boolean
  can_reset: boolean
}
const tr = (key: string) => t('console.activity.' + key)

export function ConsoleMemberActivityRoute() {
  const [query] = useSearchParams()
  const id = Number(query.get('user_id'))
  const kind = query.get('kind')
  return (
    <>
      <Styled.H1>{tr('title')}</Styled.H1>
      {Number.isSafeInteger(id) && id > 0 ? (
        <ConsoleMemberActivity key={id} userId={id} initialKind={kind === 'votes' || kind === 'posts' ? kind : 'edits'} standalone />
      ) : (
        <Styled.Notice>{tr('missing_account')}</Styled.Notice>
      )}
      <Styled.Shortcut to="/console/users">{t('console.accounts.done')}</Styled.Shortcut>
    </>
  )
}

export default function ConsoleMemberActivity({
  userId,
  standalone = false,
  initialKind = 'edits',
}: {
  userId: number
  standalone?: boolean
  initialKind?: Kind
}) {
  const [open, setOpen] = React.useState(standalone)
  const [kind, setKind] = React.useState<Kind>(initialKind)
  const [page, setPage] = React.useState(1)
  const [version, reload] = React.useReducer(i => i + 1, 0)
  const [data, setData] = React.useState<Activity | null>(null)
  const [loadFailed, setLoadFailed] = React.useState(false)
  const [busy, setBusy] = React.useState(false)
  const [status, setStatus] = React.useState<{ ok: boolean; text: string } | null>(null)
  const writing = React.useRef(false)

  React.useEffect(() => {
    if (!open) return
    const ctrl = new AbortController()
    setData(null)
    setLoadFailed(false)
    wFetch<Activity>(`/pw-api/console/users/activity?user_id=${userId}&kind=${kind}&page=${page}`, { signal: ctrl.signal, cache: 'no-store' })
      .then(next => {
        if (!ctrl.signal.aborted) setData(next)
      })
      .catch(() => {
        if (!ctrl.signal.aborted) setLoadFailed(true)
      })
    return () => ctrl.abort()
  }, [open, kind, page, userId, version])

  async function reset() {
    if (writing.current || !window.confirm(t('console.activity.reset_confirm', { id: userId }))) return
    writing.current = true
    setBusy(true)
    setStatus(null)
    try {
      const result = await wFetch<{ removed: number }>('/pw-api/console/users/reset-votes', {
        method: 'POST',
        sendJson: true,
        body: { user_id: userId },
      })
      setStatus({ ok: true, text: t('console.activity.reset_done', { n: result.removed }) })
      setPage(1)
      reload()
    } catch (e) {
      setStatus({ ok: false, text: e instanceof APIError ? e.message : tr('reset_failed') })
    } finally {
      writing.current = false
      setBusy(false)
    }
  }

  return (
    <details open={standalone || undefined} onToggle={e => setOpen(e.currentTarget.open)}>
      <summary>{tr('title')}</summary>
      {open && (
        <>
          <Styled.Field>
            <Styled.Label>
              {tr('type')}{' '}
              <select
                value={kind}
                disabled={busy}
                onChange={e => {
                  setKind(e.target.value as Kind)
                  setPage(1)
                  setStatus(null)
                }}
              >
                {(['edits', 'votes', 'posts'] as const).map(k => (
                  <option key={k} value={k}>
                    {tr(k)}
                  </option>
                ))}
              </select>
            </Styled.Label>
          </Styled.Field>
          {status && <Styled.Notice $kind={status.ok ? 'ok' : 'error'}>{status.text}</Styled.Notice>}
          {loadFailed ? (
            <>
              <Styled.Notice>{tr('load_failed')}</Styled.Notice>
              <Styled.Button type="button" onClick={reload}>
                {t('console.accounts.retry')}
              </Styled.Button>
            </>
          ) : !data ? (
            <Styled.Loading>{tr('loading')}</Styled.Loading>
          ) : (
            <>
              {data.rows.length ? (
                <ul>
                  {data.rows.map((row, i) => (
                    <li key={i}>
                      <a href={row.href}>{row.title}</a>
                      {row.info && `: ${row.info}`}
                      {row.at && (
                        <>
                          {' '}
                          · <time dateTime={row.at}>{new Date(row.at).toLocaleString()}</time>
                        </>
                      )}
                    </li>
                  ))}
                </ul>
              ) : (
                <Styled.Desc>{tr('empty')}</Styled.Desc>
              )}
              <Styled.RowButton type="button" disabled={page === 1 || busy} onClick={() => setPage(page - 1)}>
                {tr('previous')}
              </Styled.RowButton>
              <Styled.RowButton type="button" disabled={!data.more || busy} onClick={() => setPage(page + 1)}>
                {tr('next')}
              </Styled.RowButton>
              {kind === 'votes' && data.can_reset && (
                <Styled.Button type="button" disabled={busy} onClick={reset}>
                  {tr('reset')}
                </Styled.Button>
              )}
            </>
          )}
        </>
      )}
    </details>
  )
}
