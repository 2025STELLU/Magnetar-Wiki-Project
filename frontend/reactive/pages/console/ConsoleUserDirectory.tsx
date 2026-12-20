import * as React from 'react'
import { useEffect, useState } from 'react'
import { Link, useLocation } from 'react-router-dom'
import { ConsoleUserEntry, searchConsoleUsers } from '~api/console'
import { useConfigContext } from '~reactive/config'
import { DirectoryPage, listConsoleUsers } from '~api/console-directory'
import { t } from '~util/i18n'
import * as Styled from './Console.styles'

const label = (key: string, vars?: Record<string, string | number>) => t('console.directory.' + key, vars)
const types = ['normal', 'wikidot', 'bot', 'system']

interface Props {
  disabled: boolean
  selectedId?: number
  revision: number
  select: (user: ConsoleUserEntry) => void
}

function StaffDirectory({ disabled, selectedId, revision, select }: Props) {
  const { consoleTools } = useConfigContext()
  const { search } = useLocation()
  const roleParam = new URLSearchParams(search).get('role') || ''
  const [filters, setFilters] = useState({ q: '', type: '', role: roleParam, state: '', page: 1 })
  const [data, setData] = useState<DirectoryPage>()
  const [loading, setLoading] = useState(true)
  const [failed, setFailed] = useState(false)
  const [retry, setRetry] = useState(0)
  useEffect(() => { setFilters(f => f.role === roleParam ? f : { ...f, role: roleParam, page: 1 }) }, [roleParam])
  useEffect(() => {
    const ctl = new AbortController()
    setLoading(true)
    setFailed(false)
    const p = new URLSearchParams()
    for (const [k, v] of Object.entries(filters)) if (v !== '') p.set(k, String(v).trim())
    const timer = window.setTimeout(() => {
      listConsoleUsers(p, ctl.signal)
        .then(next => { if (!ctl.signal.aborted) setData(next) })
        .catch(() => { if (!ctl.signal.aborted) { setData(undefined); setFailed(true) } })
        .finally(() => { if (!ctl.signal.aborted) setLoading(false) })
    }, filters.q ? 220 : 0)
    return () => { ctl.abort(); window.clearTimeout(timer) }
  }, [filters, revision, retry])
  const filter = (key: 'q' | 'type' | 'role' | 'state', value: string) =>
    setFilters(prev => ({ ...prev, [key]: value, page: 1 }))
  const pages = data ? Math.max(1, Math.ceil(data.total / data.page_size)) : 1
  return (
    <section aria-label={label('title')}>
      {consoleTools?.some(k => k === 'newuser' || k === 'newbot') && (
        <p style={{ display: 'flex', flexWrap: 'wrap', gap: 12 }}>
          {consoleTools?.includes('newuser') && <>
            <Link to="/console/users/new">{label('new')}</Link>
            <Link to="/console/invites?mode=mail">{label('mail_invite')}</Link>
            {consoleTools.includes('invites') && <Link to="/console/invites">{label('invite_links')}</Link>}
            <Link to="/console/invites?mode=claim">{label('claim_link')}</Link>
          </>}
          {consoleTools?.includes('newbot') && <Link to="/console/users/bot">{label('bot_new')}</Link>}
        </p>
      )}
      <Styled.Field>
        <Styled.Label htmlFor="console-user-find">{label('search')}</Styled.Label>
        <Styled.Input id="console-user-find" maxLength={128} value={filters.q}
          placeholder={label('placeholder')} onChange={e => filter('q', e.target.value)} />
      </Styled.Field>
      <div style={{ display: 'flex', flexWrap: 'wrap', alignItems: 'center', gap: 14 }}>
        <label>{label('type')}{' '}
          <select aria-label={label('type')} value={filters.type} onChange={e => filter('type', e.target.value)}>
            <option value="">{label('all')}</option>
            {types.map(kind => <option key={kind} value={kind}>{label(kind)}</option>)}
          </select>
        </label>
        <label>{label('role')}{' '}
          <select aria-label={label('role')} value={filters.role} onChange={e => filter('role', e.target.value)}>
            <option value="">{label('all')}</option>
            {filters.role && !data?.roles.some(r => String(r.id) === filters.role) &&
              <option value={filters.role}>{label('role')} #{filters.role}</option>}
            {data?.roles.map(r => <option key={r.id} value={r.id}>{r.name}</option>)}
          </select>
        </label>
        <label><input type="checkbox" checked={filters.state === 'banned'}
          onChange={e => filter('state', e.target.checked ? 'banned' : '')} /> {label('only_banned')}</label>
      </div>
      {loading ? <Styled.Loading>{label('loading')}</Styled.Loading> : failed ? (
        <p role="alert">{label('failed')}{' '}<button type="button" onClick={() => setRetry(i => i + 1)}>{label('retry')}</button></p>
      ) : data && (
        <>
          {data.users.length ? (
            <div style={{ overflowX: 'auto' }}>
              <Styled.Table><thead><tr>
                <th>{label('name')}</th><th>{label('type')}</th><th>{label('state')}</th><th>{label('level')}</th>
                {data.see_email && <th>{label('email')}</th>}
              </tr></thead><tbody>
                {data.users.map(u => <tr key={u.id} style={{ background: selectedId === u.id ? 'var(--wash)' : undefined }}>
                  <td><button type="button" disabled={disabled} onClick={() => select(u)}>
                    <strong>{(u.type === 'wikidot' && u.wikidot_username) || u.username}</strong>
                  </button>{u.display_name && u.display_name !== u.username && u.display_name !== u.wikidot_username &&
                    <span style={{ marginLeft: 8 }}>{u.display_name}</span>}</td>
                  <td>{label(u.type)}</td><td>{label(u.state)}</td><td>{u.level}</td>
                  {data.see_email && <td>{u.email || '—'}</td>}
                </tr>)}
              </tbody></Styled.Table>
            </div>
          ) : <Styled.Desc>{label('empty')}</Styled.Desc>}
          <nav aria-label={label('paging')} style={{ display: 'flex', flexWrap: 'wrap', gap: 10, alignItems: 'center' }}>
            <button type="button" disabled={data.page <= 1}
              onClick={() => setFilters(prev => ({ ...prev, page: data.page - 1 }))}>{label('prev')}</button>
            <span role="status">{label('count', { page: data.page, pages, total: data.total })}</span>
            <button type="button" disabled={data.page >= pages}
              onClick={() => setFilters(prev => ({ ...prev, page: data.page + 1 }))}>{label('next')}</button>
          </nav>
        </>
      )}
    </section>
  )
}

// Staff-less delegates retain the original narrow lookup; only staff can browse.
function DelegateSearch({ disabled, select, revision }: Props) {
  const [q, setQ] = useState('')
  const [users, setUsers] = useState<ConsoleUserEntry[]>([])
  const [busy, setBusy] = useState(false)
  const [failed, setFailed] = useState(false)
  useEffect(() => {
    let active = true
    const query = q.trim()
    setUsers([])
    setFailed(false)
    const ready = Array.from(query).length >= 2
    setBusy(ready)
    if (!ready) return
    const timer = window.setTimeout(() => {
      searchConsoleUsers(query)
        .then(r => { if (active) setUsers(r.users) })
        .catch(() => { if (active) setFailed(true) })
        .finally(() => { if (active) setBusy(false) })
    }, 250)
    return () => { active = false; window.clearTimeout(timer) }
  }, [q, revision])
  return (
    <Styled.Field>
      <Styled.Label htmlFor="console-user-find">{label('search')}</Styled.Label>
      <Styled.Input id="console-user-find" value={q} maxLength={128} placeholder={t('console.users.search_placeholder')} onChange={e => setQ(e.target.value)} />
      {busy ? <Styled.Loading>{label('loading')}</Styled.Loading> : failed ? <p role="alert">{label('failed')}</p>
        : users.length ? <ul>{users.map(u => <li key={u.id}>
          <button type="button" disabled={disabled} onClick={() => select(u)}>{u.username} · {u.display_name || u.username} · Lv{u.level}</button>
        </li>)}</ul> : Array.from(q.trim()).length >= 2 && <p>{label('empty')}</p>}
    </Styled.Field>
  )
}

export default function ConsoleUserDirectory(props: Props) {
  return useConfigContext().user.staff ? <StaffDirectory {...props} /> : <DelegateSearch {...props} />
}
