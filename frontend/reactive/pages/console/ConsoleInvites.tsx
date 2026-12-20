import * as React from 'react'
import { useEffect, useState } from 'react'
import { useSearchParams } from 'react-router-dom'
import {
  clearSuspiciousAddresses,
  ConsoleInvite,
  ConsoleInviteOptions,
  createInvite,
  InviteMode,
  listInviteOptions,
  listInvites,
  listSuspiciousUsers,
  resendInvite,
  revokeInvite,
  SuspiciousUser,
} from '~api/console-invites'
import useConstCallback from '~util/const-callback'
import { APIError } from '~util/fetch-util'
import { t } from '~util/i18n'
import * as Styled from './Console.styles'

type Tab = 'invites' | 'suspicious'

const ConsoleInvites: React.FC = () => {
  const [query, setQuery] = useSearchParams()
  const rawStatus = query.get('status')
  const status = rawStatus === 'unused' || rawStatus === 'used' ? rawStatus : ''
  const [page, setPage] = useState(1)
  const [more, setMore] = useState(false)
  const listEpoch = React.useRef(0)
  const tab: Tab = query.get('tab') === 'suspicious' ? 'suspicious' : 'invites'
  const [invites, setInvites] = useState<ConsoleInvite[]>([])
  const [susUsers, setSusUsers] = useState<SuspiciousUser[]>([])
  const [susForbidden, setSusForbidden] = useState(false)
  const [loading, setLoading] = useState(true)
  const [options, setOptions] = useState<ConsoleInviteOptions | null>(null)
  const requestedMode = query.get('mode')
  const requestedUser = query.get('user_id') ?? ''
  const [mode, setMode] = useState<InviteMode>(
    requestedMode === 'mail' || requestedMode === 'claim' || requestedMode === 'activate' ? requestedMode : 'link',
  )
  const [claimInput, setClaimInput] = useState('')
  const [claimQuery, findClaim] = useState('')
  const [optionsBusy, setOptionsBusy] = useState(false)
  const [optionsFailed, setOptionsFailed] = useState(false)
  const [optionsRevision, retryOptions] = React.useReducer(x => x + 1, 0)
  const pending = React.useRef(false)
  const [email, setEmail] = useState('')
  const [creating, setCreating] = useState(false)
  const [newUrl, setNewUrl] = useState<string | null>(null)
  const [copied, setCopied] = useState(false)
  const [notice, setNotice] = useState<{ kind: 'ok' | 'error'; text: string } | null>(null)

  const reloadInvites = useConstCallback(async () => {
    const epoch = ++listEpoch.current
    try {
      const r = await listInvites(page, status)
      if (epoch === listEpoch.current) {
        setInvites(r.invites)
        setMore(r.more)
      }
    } catch {
      if (epoch !== listEpoch.current) return
      setNotice({ kind: 'error', text: t('console.invites.load_failed') })
    }
  })

  const reloadSuspicious = useConstCallback(async () => {
    try {
      const r = await listSuspiciousUsers()
      setSusUsers(r.users)
      setSusForbidden(false)
    } catch (e: any) {
      // 403 = 不是超管：只显示提示，不报错
      if (e && (e.status === 403 || e.status === 401)) {
        setSusForbidden(true)
      } else {
        setNotice({ kind: 'error', text: t('console.invites.load_failed') })
      }
    }
  })

  useEffect(() => {
    setLoading(true)
    Promise.all([reloadInvites(), reloadSuspicious()]).finally(() => setLoading(false))
  }, [reloadInvites, reloadSuspicious, page, status])

  useEffect(() => {
    const controller = new AbortController()
    setOptionsBusy(true)
    setOptionsFailed(false)
    listInviteOptions(claimQuery, controller.signal)
      .then(value => {
        if (!controller.signal.aborted) setOptions(value)
      })
      .catch(() => {
        if (!controller.signal.aborted) setOptionsFailed(true)
      })
      .finally(() => {
        if (!controller.signal.aborted) setOptionsBusy(false)
      })
    return () => controller.abort()
  }, [claimQuery, optionsRevision])

  const onCreate = useConstCallback(async (e: React.FormEvent<HTMLFormElement>) => {
    e.preventDefault()
    if (pending.current) return
    const data = new FormData(e.currentTarget)
    const target = Number(data.get('target') || 0)
    const roles = data.getAll('roles').map(Number)
    pending.current = true
    setCreating(true)
    setNotice(null)
    setNewUrl(null)
    setCopied(false)
    try {
      const r = await createInvite({ mode, email: mode === 'claim' ? '' : email.trim(), target, roles })
      setNewUrl(r.url ?? null)
      setEmail('')
      setNotice({ kind: 'ok', text: t(r.sent ? 'console.invites.sent' : 'console.invites.created') })
      await reloadInvites()
    } catch (error) {
      const reason = error instanceof APIError && error.message ? error.message : t('console.invites.create_failed')
      await reloadInvites()
      setNotice({ kind: 'error', text: reason })
    } finally {
      pending.current = false
      setCreating(false)
    }
  })

  const onResend = useConstCallback(async (id: number) => {
    if (pending.current || !window.confirm(t('console.invites.resend_confirm'))) return
    pending.current = true
    setCreating(true)
    try {
      await resendInvite(id)
      setNotice({ kind: 'ok', text: t('console.invites.sent') })
    } catch (error) {
      setNotice({ kind: 'error', text: error instanceof APIError ? error.message : t('console.invites.create_failed') })
    } finally {
      pending.current = false
      setCreating(false)
    }
  })

  const onCopy = useConstCallback(async () => {
    if (!newUrl) return
    try {
      await navigator.clipboard.writeText(newUrl)
      setCopied(true)
      setTimeout(() => setCopied(false), 2000)
    } catch {
      // 剪贴板不可用时，用户手动复制
    }
  })

  const onRevoke = useConstCallback(async (id: number) => {
    if (!window.confirm(t('console.invites.revoke_confirm'))) return
    try {
      await revokeInvite(id)
      setNewUrl(null)
      setNotice({ kind: 'ok', text: t('console.invites.revoked') })
      await reloadInvites()
    } catch {
      setNotice({ kind: 'error', text: t('console.invites.revoke_failed') })
    }
  })

  const onClearSus = useConstCallback(async (userId?: number) => {
    if (!window.confirm(t('console.invites.clear_confirm'))) return
    try {
      const r = await clearSuspiciousAddresses(userId)
      setNotice({
        kind: 'ok',
        text: t('console.invites.cleared', { n: String(r.cleared) }),
      })
      await reloadSuspicious()
    } catch {
      setNotice({ kind: 'error', text: t('console.invites.clear_failed') })
    }
  })

  const tabBtn = (key: Tab, label: string) => (
    <Styled.Button
      key={key}
      onClick={() => setQuery(current => {
        const next = new URLSearchParams(current)
        if (key === 'suspicious') next.set('tab', key)
        else next.delete('tab')
        return next
      })}
      style={{
        background: tab === key ? undefined : '#e8e8e8',
        color: tab === key ? undefined : '#333',
      }}
    >
      {label}
    </Styled.Button>
  )

  return (
    <>
      <Styled.H1>{t('console.invites.title')}</Styled.H1>
      <Styled.Desc>{t('console.invites.desc')}</Styled.Desc>
      {notice && <Styled.Notice $kind={notice.kind === 'ok' ? 'ok' : undefined}>{notice.text}</Styled.Notice>}

      <div style={{ display: 'flex', gap: 12, marginBottom: 16 }}>
        {tabBtn('invites', t('console.invites.tab_invites'))}
        {tabBtn('suspicious', t('console.invites.tab_suspicious'))}
      </div>

      {loading ? (
        <Styled.Loading>{t('console.invites.loading')}</Styled.Loading>
      ) : tab === 'invites' ? (
        <>
          {optionsFailed && (
            <>
              <Styled.Notice>{t('console.invites.options_failed')}</Styled.Notice>
              <Styled.Button onClick={retryOptions}>{t('console.accounts.retry')}</Styled.Button>
            </>
          )}
          {options?.can_invite && !optionsFailed && (
            <>
              {mode === 'claim' && (
                <form
                  onSubmit={e => {
                    e.preventDefault()
                    if (claimQuery === claimInput.trim()) retryOptions()
                    else findClaim(claimInput.trim())
                  }}
                >
                  <Styled.Field>
                    <Styled.Label htmlFor="invite-find">{t('console.invites.claim_find')}</Styled.Label>
                    <Styled.Input id="invite-find" value={claimInput} maxLength={120} onChange={e => setClaimInput(e.target.value)} />
                    <Styled.Button type="submit" disabled={optionsBusy}>
                      {t('console.invites.claim_search')}
                    </Styled.Button>
                  </Styled.Field>
                </form>
              )}
              <form onSubmit={onCreate} key={mode} autoComplete="off">
                <Styled.Field>
                  <Styled.Label htmlFor="invite-mode">{t('console.invites.mode')}</Styled.Label>
                  <select
                    id="invite-mode"
                    value={mode}
                    onChange={e => {
                      setMode(e.target.value as InviteMode)
                      setNewUrl(null)
                    }}
                    disabled={creating}
                  >
                    <option value="link">{t('console.invites.link')}</option>
                    <option value="mail" disabled={!options.mail_available}>
                      {t('console.invites.mail')}
                    </option>
                    {(options.can_claim || mode === 'claim') && (
                      <option disabled={!options.can_claim} value="claim">
                        {t('console.invites.claim')}
                      </option>
                    )}
                    {(options.can_claim || mode === 'activate') && (
                      <option value="activate" disabled={!options.can_claim || !options.mail_available}>
                        {t('console.invites.activate')}
                      </option>
                    )}
                  </select>
                  {!options.mail_available && <Styled.Desc>{t('console.invites.no_mail')}</Styled.Desc>}
                </Styled.Field>
                {mode !== 'claim' && (
                  <Styled.Field>
                    <Styled.Label htmlFor="invite-email">{t('console.invites.email_label')}</Styled.Label>
                    <Styled.Input
                      id="invite-email"
                      type="email"
                      value={email}
                      placeholder="user@example.com"
                      required
                      maxLength={254}
                      onChange={e => setEmail(e.target.value)}
                    />
                  </Styled.Field>
                )}
                {mode === 'claim' && (
                  <Styled.Field>
                    <Styled.Label htmlFor="invite-target">{t('console.invites.claim_account')}</Styled.Label>
                    <select id="invite-target" name="target" required key={claimQuery}>
                      <option value="">{t('console.invites.choose_account')}</option>
                      {options.waiting.map(({ id, name }) => (
                        <option key={id} value={id}>
                          {name} #{id}
                        </option>
                      ))}
                    </select>
                  </Styled.Field>
                )}
                {mode === 'activate' && (
                  <Styled.Field>
                    <Styled.Label htmlFor="invite-target">{t('console.invites.activate_id')}</Styled.Label>
                    <Styled.Input
                      id="invite-target"
                      name="target"
                      type="number"
                      min={1}
                      required
                      defaultValue={/^\d+$/.test(requestedUser) ? requestedUser : undefined}
                    />
                    <Styled.Desc>{t('console.invites.activate_hint')}</Styled.Desc>
                  </Styled.Field>
                )}
                {!!options.roles.length && (
                  <Styled.Field as="fieldset">
                    <legend>{t('console.accounts.roles')}</legend>
                    {options.roles.map(role => (
                      <div key={role.id}>
                        <label>
                          <input name="roles" type="checkbox" value={role.id} /> {role.name}
                        </label>
                      </div>
                    ))}
                  </Styled.Field>
                )}
                <Styled.Button
                  type="submit"
                  disabled={
                    creating ||
                    optionsBusy ||
                    ((mode === 'mail' || mode === 'activate') && !options.mail_available) ||
                    ((mode === 'claim' || mode === 'activate') && !options.can_claim)
                  }
                >
                  {creating ? t('console.invites.creating') : t('console.invites.create')}
                </Styled.Button>
              </form>
            </>
          )}

          {newUrl && (
            <Styled.Notice $kind="ok">
              <div style={{ marginBottom: 8 }}>{t('console.invites.new_url')}</div>
              <div style={{ display: 'flex', gap: 8, alignItems: 'center' }}>
                <code
                  style={{
                    flex: 1,
                    overflow: 'hidden',
                    textOverflow: 'ellipsis',
                    whiteSpace: 'nowrap',
                    background: '#f4f4f4',
                    padding: '6px 8px',
                    borderRadius: 4,
                  }}
                >
                  {newUrl}
                </code>
                <Styled.Button onClick={onCopy}>{copied ? t('console.invites.copied') : t('console.invites.copy')}</Styled.Button>
              </div>
            </Styled.Notice>
          )}

          <Styled.Field>
            <Styled.Label htmlFor="invite-status">{t('console.invites.col_status')}</Styled.Label>
            <select
              id="invite-status"
              value={status}
              onChange={event => {
                setPage(1)
                setQuery(event.target.value ? { status: event.target.value } : {}, { replace: true })
              }}
            >
              <option value="">{t('console.invites.all_states')}</option>
              <option value="unused">{t('console.invites.unused')}</option>
              <option value="used">{t('console.invites.used_filter')}</option>
            </select>
          </Styled.Field>
          <Styled.Table>
            <thead>
              <tr>
                <th>{t('console.invites.col_email')}</th>
                <th>{t('console.invites.col_status')}</th>
                <th>{t('console.invites.col_created')}</th>
                <th>{t('console.invites.col_action')}</th>
              </tr>
            </thead>
            <tbody>
              {invites.length === 0 && (
                <tr>
                  <td colSpan={4} style={{ color: '#888' }}>
                    {t('console.invites.empty')}
                  </td>
                </tr>
              )}
              {invites.map(inv => (
                <tr key={inv.id}>
                  <td>{inv.email || inv.wikidot_name || <span style={{ color: '#888' }}>—</span>}</td>
                  <td>
                    {inv.activated_at ? (
                      <span style={{ color: '#888' }}>{t('console.invites.used', { by: inv.activated_by || '' })}</span>
                    ) : (
                      <span style={{ color: '#2a7' }}>{t('console.invites.unused')}</span>
                    )}
                  </td>
                  <td style={{ color: '#888', fontSize: 13 }}>{new Date(inv.created_at).toLocaleString()}</td>
                  <td>
                    {inv.url && (
                      <Styled.RowButton
                        onClick={() => {
                          setNewUrl(inv.url)
                          setCopied(false)
                        }}
                      >
                        {t('console.invites.new_url')}
                      </Styled.RowButton>
                    )}
                    {!inv.activated_at && inv.delivery === 'email' && options?.mail_available && (
                      <Styled.RowButton disabled={creating} onClick={() => onResend(inv.id)}>
                        {t('console.invites.resend')}
                      </Styled.RowButton>
                    )}
                    {!inv.activated_at && (
                      <Styled.Button onClick={() => onRevoke(inv.id)} style={{ background: '#a33', padding: '4px 10px', fontSize: 13 }}>
                        {t('console.invites.revoke')}
                      </Styled.Button>
                    )}
                  </td>
                </tr>
              ))}
            </tbody>
          </Styled.Table>
          <Styled.RowButton disabled={page <= 1} onClick={() => setPage(p => p - 1)}>
            {t('console.activity.previous')}
          </Styled.RowButton>
          <Styled.RowButton disabled={!more} onClick={() => setPage(p => p + 1)}>
            {t('console.activity.next')}
          </Styled.RowButton>
        </>
      ) : susForbidden ? (
        <Styled.Notice>{t('console.invites.sus_forbidden')}</Styled.Notice>
      ) : (
        <>
          <Styled.Desc>{t('console.invites.sus_desc')}</Styled.Desc>
          <div style={{ marginBottom: 12 }}>
            <Styled.Button onClick={() => onClearSus()} style={{ background: '#a33' }}>
              {t('console.invites.clear_all')}
            </Styled.Button>
          </div>
          <Styled.Table>
            <thead>
              <tr>
                <th>{t('console.invites.col_user')}</th>
                <th>{t('console.invites.col_ip')}</th>
                <th>{t('console.invites.col_action')}</th>
              </tr>
            </thead>
            <tbody>
              {susUsers.length === 0 && (
                <tr>
                  <td colSpan={3} style={{ color: '#888' }}>
                    {t('console.invites.sus_empty')}
                  </td>
                </tr>
              )}
              {susUsers.map(u => (
                <tr key={`${u.id}-${u.ip || ''}`}>
                  <td>
                    <a href={`/-/users/${u.id}-${encodeURIComponent(u.username)}`}>{u.username}</a>
                  </td>
                  <td>
                    <code>{u.ip || <span style={{ color: '#888' }}>—</span>}</code>
                  </td>
                  <td>
                    <Styled.Button onClick={() => onClearSus(u.id)} style={{ background: '#a33', padding: '4px 10px', fontSize: 13 }}>
                      {t('console.invites.clear_user')}
                    </Styled.Button>
                  </td>
                </tr>
              ))}
            </tbody>
          </Styled.Table>
        </>
      )}
    </>
  )
}

export default ConsoleInvites
