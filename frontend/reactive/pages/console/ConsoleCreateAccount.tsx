import * as React from 'react'
import { flushSync } from 'react-dom'
import { APIError, wFetch } from '~util/fetch-util'
import { t } from '~util/i18n'
import * as Styled from './Console.styles'

type RoleOption = { id: number; name: string }
type Receipt = { id: number; generated_password?: string; bot_key?: string }
const msg = (key: string) => t('console.accounts.' + key)

function CreateAccount({ bot }: { bot: boolean }) {
  const endpoint = '/pw-api/console/accounts/' + (bot ? 'bot' : 'new')
  const [options, setOptions] = React.useState<RoleOption[] | null>(null)
  const [loadError, setLoadError] = React.useState(false)
  const [attempt, retry] = React.useReducer(n => n + 1, 0)
  const [error, setError] = React.useState('')
  const [busy, setBusy] = React.useState(false)
  const [result, setResult] = React.useState<(Receipt & { name: string }) | null>(null)
  const epoch = React.useRef(0)
  const submitting = React.useRef(false)
  const pass = React.useRef<HTMLInputElement>(null)

  React.useEffect(() => {
    if (bot) return
    const controller = new AbortController()
    setLoadError(false)
    wFetch<{ roles: RoleOption[] }>(endpoint, { signal: controller.signal, cache: 'no-store' })
      .then(data => {
        if (!controller.signal.aborted) setOptions(data.roles)
      })
      .catch(() => {
        if (!controller.signal.aborted) setLoadError(true)
      })
    return () => controller.abort()
  }, [endpoint, bot, attempt])

  React.useEffect(() => {
    // Discard secrets before a browser stores this document in its back/forward cache.
    const forget = () => {
      epoch.current++
      submitting.current = false
      if (pass.current) pass.current.value = ''
      flushSync(() => {
        setResult(null)
        setBusy(false)
      })
    }
    window.addEventListener('pagehide', forget)
    return () => {
      epoch.current++
      window.removeEventListener('pagehide', forget)
    }
  }, [])

  async function submit(e: React.FormEvent<HTMLFormElement>) {
    e.preventDefault()
    if (submitting.current || (!bot && !options)) return
    const fields = new FormData(e.currentTarget)
    const username = String(fields.get('username') || '').trim()
    const body = bot
      ? { username }
      : {
          username,
          display_name: fields.get('display_name'),
          password: fields.get('password'),
          is_active: fields.has('active'),
          must_change_password: fields.has('must_change'),
          join_site: fields.has('join'),
          roles: fields.getAll('roles').map(Number),
        }
    const when = epoch.current
    submitting.current = true
    setBusy(true)
    setError('')
    try {
      const receipt = await wFetch<Receipt>(endpoint, { method: 'POST', sendJson: true, body, cache: 'no-store' })
      if (when === epoch.current) setResult({ ...receipt, name: username })
    } catch (err) {
      if (when === epoch.current) setError(err instanceof APIError && err.status >= 400 ? err.message : msg('unknown'))
    } finally {
      if (when === epoch.current) {
        submitting.current = false
        setBusy(false)
      }
    }
  }

  return (
    <>
      <Styled.H1>{t(bot ? 'console.nav.newbot' : 'console.nav.newuser')}</Styled.H1>
      <Styled.Desc>{msg(bot ? 'bot_desc' : 'user_desc')}</Styled.Desc>
      {result ? (
        <>
          <Styled.Notice $kind="ok">{t('console.accounts.made', { name: result.name, id: result.id })}</Styled.Notice>
          {(result.generated_password || result.bot_key) && (
            <Styled.Field>
              <Styled.Label htmlFor="account-receipt">{msg(bot ? 'bot_key' : 'generated')}</Styled.Label>
              <Styled.Input
                id="account-receipt"
                readOnly
                autoComplete="off"
                spellCheck={false}
                value={result.generated_password || result.bot_key}
                aria-describedby="account-once"
                onFocus={e => e.currentTarget.select()}
              />
              <Styled.Desc id="account-once">{msg('receipt')}</Styled.Desc>
            </Styled.Field>
          )}
          <Styled.Shortcut to="/console/users">{msg('done')}</Styled.Shortcut>
        </>
      ) : !bot && !options ? (
        loadError ? (
          <>
            <Styled.Notice>{msg('load_error')}</Styled.Notice>
            <Styled.Button onClick={retry}>{msg('retry')}</Styled.Button>
          </>
        ) : (
          <Styled.Loading>{msg('loading')}</Styled.Loading>
        )
      ) : (
        <form onSubmit={submit} autoComplete="off">
          {error && <Styled.Notice>{error}</Styled.Notice>}
          <Styled.Field>
            <Styled.Label htmlFor="account-name">{msg('username')}</Styled.Label>
            <Styled.Input id="account-name" name="username" required maxLength={150} pattern=".*\S.*" />
          </Styled.Field>
          {!bot && (
            <>
              <Styled.Field>
                <Styled.Label htmlFor="account-display">{msg('display')}</Styled.Label>
                <Styled.Input id="account-display" name="display_name" maxLength={150} />
              </Styled.Field>
              <Styled.Field>
                <Styled.Label htmlFor="account-password">{msg('password')}</Styled.Label>
                <Styled.Input
                  id="account-password"
                  name="password"
                  type="password"
                  minLength={8}
                  ref={pass}
                  autoComplete="new-password"
                  aria-describedby="account-password-hint"
                />
                <Styled.Desc id="account-password-hint">{msg('password_hint')}</Styled.Desc>
              </Styled.Field>
              {['active', 'must_change', 'join'].map(key => (
                <Styled.Field key={key}>
                  <label>
                    <input type="checkbox" name={key} defaultChecked /> {msg(key)}
                  </label>
                </Styled.Field>
              ))}
              {!!options?.length && (
                <Styled.Field as="fieldset">
                  <legend>{msg('roles')}</legend>
                  {options.map(role => (
                    <div key={role.id}>
                      <label>
                        <input type="checkbox" name="roles" value={role.id} /> {role.name}
                      </label>
                    </div>
                  ))}
                </Styled.Field>
              )}
            </>
          )}
          <Styled.Button type="submit" disabled={busy}>
            {msg(busy ? 'creating' : 'create')}
          </Styled.Button>
        </form>
      )}
    </>
  )
}

export const ConsoleNewUser = () => <CreateAccount bot={false} />
export const ConsoleNewBot = () => <CreateAccount bot />
