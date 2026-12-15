import * as React from 'react'
import { getPagePermissions, PagePermissions, PageRule, PageSubject, savePagePermissions } from '~api/console-pages'
import { APIError } from '~util/fetch-util'
import { language, t } from '~util/i18n'
import * as Styled from './Console.styles'
import PageAccessPreview from './PageAccessPreview'
import * as A from './PagePermissions.styles'

interface Props {
  name: string
  pageId: number
  disabled: boolean
  onState: (dirty: boolean, saving: boolean) => void
  onSaved: () => void
}

type Notice = { kind: 'ok' | 'error'; text: string }
const subjectKey = (s: PageSubject) => (s.role_id != null ? 'role:' + s.role_id : 'user:' + s.username!.toLowerCase())
const subjectOf = (s: PageRule): PageSubject => (s.role_id != null ? { role_id: s.role_id } : { user_id: s.user_id, username: s.username })

function summary(rules: PageRule[]) {
  return JSON.stringify(rules.map(rule => [subjectKey(rule), rule.permission, rule.allowed]).sort())
}

function failure(err: unknown, fallback: string): Notice {
  if (err instanceof APIError) {
    if (err.status === 409) return { kind: 'error', text: t('console.acl.conflict') }
    if (err.status === 403 || err.status === 401) return { kind: 'error', text: t('console.acl.denied') }
    if (err.status === 404) return { kind: 'error', text: t('console.acl.missing') }
    if (err.status === 400 && err.error) return { kind: 'error', text: err.error }
  }
  return { kind: 'error', text: t(fallback) }
}

const ConsolePagePermissions: React.FC<Props> = ({ name, pageId, disabled, onState, onSaved }) => {
  const [open, setOpen] = React.useState(false)
  const [page, setPage] = React.useState<PagePermissions>()
  const [rules, setRules] = React.useState<PageRule[]>([])
  const [kind, setKind] = React.useState<'role' | 'user'>('role')
  const [role, setRole] = React.useState<number>()
  const [username, setUsername] = React.useState('')
  const [user, setUser] = React.useState<PageSubject>()
  const [loading, setLoading] = React.useState(false)
  const [saving, setSaving] = React.useState(false)
  const [stale, setStale] = React.useState(false)
  const [notice, setNotice] = React.useState<Notice>()
  const current = React.useRef<AbortController>()
  const dirty = React.useMemo(() => !!page && summary(rules) !== summary(page.rules), [page, rules])
  const busy = loading || saving || disabled
  const subjects = React.useMemo(() => new Map(rules.map(r => [subjectKey(r), subjectOf(r)])), [rules])
  const target = kind === 'role' ? (role ? { role_id: role } : undefined) : user
  const chosen = target && subjectKey(target)
  const assigned = rules.filter(r => subjectKey(r) === chosen)

  React.useEffect(() => () => current.current?.abort(), [])
  React.useLayoutEffect(() => onState(dirty, saving), [dirty, saving, onState])
  React.useEffect(() => {
    if (!dirty && !saving) return
    const warn = (e: BeforeUnloadEvent) => {
      e.preventDefault()
      e.returnValue = ''
    }
    window.addEventListener('beforeunload', warn)
    return () => window.removeEventListener('beforeunload', warn)
  }, [dirty, saving])

  const choose = (subject: PageSubject) => {
    if (subject.role_id != null) {
      setRole(subject.role_id)
      setKind('role')
    } else {
      setUser(subject)
      setUsername(subject.username)
      setKind('user')
    }
  }

  const load = async (saved = false) => {
    if (!saved && dirty && !window.confirm(t('console.acl.discard'))) return
    current.current?.abort()
    const controller = new AbortController()
    current.current = controller
    setLoading(true)
    setNotice(undefined)
    try {
      const data = await getPagePermissions(name, controller.signal)
      if (controller.signal.aborted) return
      if (data.page_id !== pageId) {
        setStale(true)
        setNotice({ kind: 'error', text: t('console.acl.missing') })
        return
      }
      setPage(data)
      setRules(data.rules)
      setStale(false)
      const suggested = data.roles.find(r => r.slug === 'member') || data.roles[0]
      setRole(suggested?.id)
      setUser(undefined)
      setUsername('')
      const preferred = data.rules.find(r => subjectKey(r) === chosen)
      if (preferred || data.rules.length) choose(subjectOf(preferred ?? data.rules[0]))
      else setKind(suggested ? 'role' : 'user')
      if (saved) setNotice({ kind: 'ok', text: t('console.acl.saved') })
    } catch (err) {
      if (controller.signal.aborted) return
      setStale(true)
      setNotice(saved ? { kind: 'error', text: t('console.acl.refresh_failed') } : failure(err, 'console.acl.load_failed'))
    } finally {
      if (!controller.signal.aborted) setLoading(false)
    }
  }

  const assign = (permission: string, value: string) => {
    if (!target) return
    const next = rules.filter(rule => subjectKey(rule) !== chosen || rule.permission !== permission)
    if (value !== 'inherit') next.push({ ...target, permission, allowed: value === 'allow' })
    setRules(next)
    setNotice(undefined)
  }

  const save = async () => {
    if (!page || !dirty || stale || busy) return
    setSaving(true)
    setNotice(undefined)
    try {
      await savePagePermissions(page, rules)
      if (current.current?.signal.aborted) return
      setPage({ ...page, rules })
      onSaved()
      await load(true)
    } catch (err) {
      if (current.current?.signal.aborted) return
      if (err instanceof APIError && [401, 403, 404, 409].includes(err.status)) setStale(true)
      setNotice(failure(err, 'console.acl.save_failed'))
    } finally {
      setSaving(false)
    }
  }

  const title = (s: PageSubject) => {
    if (s.role_id == null) return '@' + s.username
    const role = page?.roles.find(r => r.id === s.role_id)
    return role?.name || role?.slug || '#' + s.role_id
  }
  const editable = page?.permissions.some(p => p.may_grant)
  return (
    <A.Permissions aria-label={t('console.acl.title')}>
      <A.Toggle
        id="acl-toggle"
        type="button"
        aria-expanded={open}
        aria-controls="acl-editor"
        disabled={disabled || saving}
        onClick={() => {
          if (!open && !page && !loading) void load()
          setOpen(!open)
        }}
      >
        <i aria-hidden="true" className="fas fa-user-shield" />
        <strong>{t('console.acl.title')}</strong>
        {dirty && <small>{t('console.acl.pending')}</small>}
        <i aria-hidden="true" className="fas fa-chevron-down" />
      </A.Toggle>
      <div id="acl-editor" hidden={!open} aria-busy={loading || saving}>
        {loading && <Styled.Loading>{t('console.acl.loading')}</Styled.Loading>}
        {page && (
          <>
            {page.protected && <p id="acl-protected">{t('console.acl.protected')}</p>}
            <p>{t('console.acl.scope')}</p>
            {!editable && <p>{t('console.acl.readonly')}</p>}
            {open && !busy && !stale && (dirty ? <p>{t('console.preview.dirty')}</p> : <PageAccessPreview page={page} />)}
            <Styled.SettingsFields disabled={busy || stale}>
              {subjects.size > 0 && (
                <A.Row id="acl-subjects">
                  <p>{t('console.acl.custom')}</p>
                  {Array.from(subjects, ([key, subject]) => (
                    <A.Choice key={key} type="button" aria-pressed={chosen === key} onClick={() => choose(subject)}>
                      {title(subject)}
                    </A.Choice>
                  ))}
                </A.Row>
              )}
              <A.Row style={{ marginBlock: 10 }}>
                <A.Choice id="acl-role-mode" type="button" aria-pressed={kind === 'role'} onClick={() => setKind('role')}>
                  {t('console.acl.role')}
                </A.Choice>
                <A.Choice id="acl-user-mode" type="button" aria-pressed={kind === 'user'} onClick={() => setKind('user')}>
                  {t('console.acl.user')}
                </A.Choice>
                {kind === 'role' && (
                  <Styled.Input
                    as="select"
                    id="acl-role"
                    aria-label={t('console.acl.choose_role')}
                    value={role || ''}
                    onChange={e => setRole(Number(e.target.value))}
                  >
                    {page.roles.map(r => (
                      <option key={r.id} value={r.id}>
                        {r.name || r.slug}
                      </option>
                    ))}
                  </Styled.Input>
                )}
              </A.Row>
              {kind === 'user' && (
                <form
                  onSubmit={e => {
                    e.preventDefault()
                    const who = username.trim()
                    if (who) choose(subjects.get(subjectKey({ username: who })) || { username: who })
                  }}
                >
                  <A.Row>
                    <Styled.Input
                      id="acl-username"
                      aria-label={t('console.acl.username')}
                      placeholder={t('console.acl.username')}
                      maxLength={150}
                      autoCapitalize="off"
                      autoComplete="off"
                      spellCheck={false}
                      value={username}
                      onChange={e => {
                        setUsername(e.target.value)
                        setUser(undefined)
                      }}
                    />
                    <Styled.Button type="submit" id="acl-use-user" disabled={!username.trim()}>
                      {t('console.acl.use_user')}
                    </Styled.Button>
                  </A.Row>
                </form>
              )}
              {target && (
                <>
                  <p aria-live="polite" style={{ marginTop: 9 }}>
                    {t('console.acl.target', { name: title(target), count: assigned.length })}
                  </p>
                  <A.Rules>
                    {page.permissions.map(p => {
                      const rule = assigned.find(r => r.permission === p.key)
                      const value = !rule ? 'inherit' : rule.allowed ? 'allow' : 'deny'
                      return (
                        <label key={p.key} htmlFor={'acl-' + p.key}>
                          {language() === 'en' ? t('console.acl.' + p.key) : p.description}
                          <Styled.Input
                            as="select"
                            id={'acl-' + p.key}
                            value={value}
                            data-state={value}
                            disabled={!p.may_grant}
                            onChange={e => assign(p.key, e.target.value)}
                          >
                            {['inherit', 'allow', 'deny'].map(mode => (
                              <option key={mode} value={mode}>
                                {t('console.acl.' + mode)}
                              </option>
                            ))}
                          </Styled.Input>
                        </label>
                      )
                    })}
                  </A.Rules>
                </>
              )}
            </Styled.SettingsFields>
          </>
        )}
        {notice && <Styled.Notice $kind={notice.kind}>{notice.text}</Styled.Notice>}
        <A.Actions>
          <A.Choice id="acl-reload" type="button" disabled={busy} onClick={() => void load()}>
            {t('console.acl.reload')}
          </A.Choice>
          {editable && (
            <Styled.Button type="button" id="acl-save" disabled={!dirty || busy || stale} onClick={save}>
              {t(saving ? 'console.acl.saving' : 'console.acl.save')}
            </Styled.Button>
          )}
        </A.Actions>
      </div>
    </A.Permissions>
  )
}

export default ConsolePagePermissions
