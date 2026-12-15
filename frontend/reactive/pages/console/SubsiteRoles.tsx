import * as React from 'react'
import { Assignment, changeSiteRole, getSiteRoles, SiteRoles, Subsite } from '~api/console-subsites'
import { APIError } from '~util/fetch-util'
import { t } from '~util/i18n'
import * as C from './Console.styles'
import * as S from './Subsites.styles'

const label = (key: string, args?: Record<string, string | number>) => t('console.subsites.' + key, args)

function failure(err: unknown, fallback: string) {
  if (err instanceof APIError) {
    const reason = err.fields?.reason
    if (reason === 'invalid') return label('username')
    if (reason && ['username', 'role', 'last_admin', 'duplicate', 'missing', 'site'].includes(reason)) return label(reason)
    if ([401, 403].includes(err.status)) return label('denied')
  }
  return label(fallback)
}

interface Props {
  site: Subsite
  busy: boolean
  setBusy: (busy: boolean) => void
}

export default function SubsiteRoles({ site, busy, setBusy }: Props) {
  const [page, setPage] = React.useState<SiteRoles>()
  const [loading, setLoading] = React.useState(true)
  const [error, setError] = React.useState('')
  const [message, setMessage] = React.useState('')
  const [username, setUsername] = React.useState('')
  const [roleId, setRoleId] = React.useState('')
  const [filter, setFilter] = React.useState('')
  const [query, setQuery] = React.useState({ username: '', offset: 0 })
  const id = site.id
  const selected = page?.roles.find(role => role.id === Number(roleId))
  const locked = busy || loading || !page

  React.useEffect(() => {
    const controller = new AbortController()
    getSiteRoles(id, query.offset, query.username, controller.signal)
      .then(result => {
        if (controller.signal.aborted) return
        if (result.siteId !== id) throw new Error()
        setPage(result)
      })
      .catch(err => {
        if (controller.signal.aborted) return
        setPage(undefined)
        setError(failure(err, 'roles_failed'))
      })
      .finally(() => {
        if (!controller.signal.aborted) setLoading(false)
      })
    return () => controller.abort()
  }, [id, query])

  function load(offset = 0, account = query.username) {
    setLoading(true)
    setError('')
    setMessage('')
    setFilter(account)
    setQuery({ username: account, offset })
  }

  function describe(id: number) {
    const role = page?.roles.find(r => r.id === id)
    return role ? role.name + ' · ' + role.slug : '#' + id
  }

  async function change(assignment?: Assignment) {
    if (locked || (!assignment && (!username.trim() || !selected))) return
    const input = {
      siteId: id,
      username: assignment?.username ?? username.trim(),
      roleId: assignment?.roleId ?? Number(roleId),
    }
    const details = { user: input.username, role: describe(input.roleId), host: site.domain }
    if (!window.confirm(label(assignment ? 'confirm_revoke' : 'confirm_grant', details))) return
    setError('')
    setMessage('')
    setBusy(true)
    try {
      const updated = await changeSiteRole(assignment ? { ...input, action: 'revoke', userId: assignment.userId } : { ...input, action: 'grant' })
      if (updated.siteId !== id) throw new Error()
      if (!assignment) {
        setUsername('')
        setRoleId('')
      }
      // A mutation returns the first page. Keep a filtered or paged view scoped.
      if (query.username || query.offset) {
        const offset = assignment && page?.assignments.length === 1 ? Math.max(0, query.offset - page.pageSize) : query.offset
        load(offset)
      } else {
        setPage(updated)
      }
      setMessage(label(assignment ? 'revoked' : 'granted', details))
    } catch (err) {
      const stale = !(err instanceof APIError) || !err.status || err.status >= 500 || [401, 403, 404, 409].includes(err.status)
      // A last-admin refusal does not invalidate the list. Keep the form available to add a replacement.
      const needsReplacement = err instanceof APIError && err.status === 409 && err.fields?.reason === 'last_admin'
      if (stale && !needsReplacement) setPage(undefined)
      setError(failure(err, 'role_failed'))
    } finally {
      setBusy(false)
    }
  }

  return (
    <>
      <p>{label('local_scope', { host: site.domain })}</p>
      {message && (
        <C.Notice $kind="ok" id="subsite-role-result">
          {message}
        </C.Notice>
      )}
      {error && <C.Notice>{error}</C.Notice>}
      {loading && <C.Loading>{label('loading')}</C.Loading>}
      {!page && !loading && (
        <C.Button type="button" onClick={() => load(0, '')}>
          {label('retry')}
        </C.Button>
      )}
      {page && (
        <>
          <S.Grant
            onSubmit={e => {
              e.preventDefault()
              void change()
            }}
            aria-busy={busy}
          >
            <div>
              <C.Label htmlFor="subsite-username">{label('account')}</C.Label>
              <C.Input
                id="subsite-username"
                value={username}
                placeholder={label('username_hint')}
                autoComplete="off"
                autoCapitalize="none"
                spellCheck={false}
                disabled={locked}
                required
                onChange={e => setUsername(e.target.value)}
              />
            </div>
            <div>
              <C.Label htmlFor="subsite-role">{label('role_label')}</C.Label>
              <C.Input as="select" id="subsite-role" required disabled={locked} value={selected?.id ?? ''} onChange={e => setRoleId(e.target.value)}>
                <option value="">{label('choose_role')}</option>
                {page.roles.map(role => (
                  <option key={role.id} value={role.id}>
                    {describe(role.id)}
                  </option>
                ))}
              </C.Input>
            </div>
            <C.Button id="subsite-grant" type="submit" disabled={locked || !selected || !username.trim()}>
              <i aria-hidden="true" className="fas fa-user-plus" /> {label('grant')}
            </C.Button>
          </S.Grant>
          <S.Help>
            <summary>{label('staff_question')}</summary>
            <p>{label('staff_help')}</p>
          </S.Help>
          <S.Row>
            <h3>{label('assigned', { total: page.total })}</h3>
            <S.Quiet disabled={locked} type="button" onClick={() => load(query.offset)}>
              <i className="fas fa-sync-alt" aria-hidden="true" /> {label('refresh')}
            </S.Quiet>
          </S.Row>
          <S.Search
            onSubmit={e => {
              e.preventDefault()
              load(0, filter.trim())
            }}
          >
            <C.Input
              type="search"
              id="subsite-filter"
              aria-label={label('filter')}
              placeholder={label('filter')}
              disabled={locked}
              autoComplete="off"
              autoCapitalize="none"
              spellCheck={false}
              value={filter}
              onChange={event => setFilter(event.target.value)}
            />
            <S.Quiet disabled={locked} type="submit">
              {label('search')}
            </S.Quiet>
          </S.Search>
          {query.username && (
            <S.Row>
              <bdi>@{query.username}</bdi>
              <S.Quiet type="button" disabled={locked} onClick={() => load(0, '')}>
                {label('all')}
              </S.Quiet>
            </S.Row>
          )}
          <S.Assignments id="subsite-assignments" aria-busy={loading}>
            {page.assignments.map(item => (
              <li key={item.userId + ':' + item.roleId}>
                <bdi>@{item.username}</bdi>
                <span data-role={page.roles.find(role => role.id === item.roleId)?.slug}>{describe(item.roleId)}</span>
                <S.Quiet
                  type="button"
                  disabled={locked}
                  aria-label={label('revoke_user', { user: item.username, role: describe(item.roleId) })}
                  onClick={() => void change(item)}
                >
                  {label('revoke')}
                </S.Quiet>
              </li>
            ))}
          </S.Assignments>
          {!page.assignments.length && <p role="status">{label('none')}</p>}
          {(page.offset > 0 || page.total > page.pageSize) && (
            <S.Row>
              <S.Quiet disabled={locked || !page.offset} type="button" onClick={() => load(Math.max(0, page.offset - page.pageSize))}>
                {label('prev')}
              </S.Quiet>
              <span>{label('page', { current: Math.floor(page.offset / page.pageSize) + 1 })}</span>
              <S.Quiet disabled={locked || page.offset + page.pageSize >= page.total} type="button" onClick={() => load(page.offset + page.pageSize)}>
                {label('next')}
              </S.Quiet>
            </S.Row>
          )}
        </>
      )}
    </>
  )
}
