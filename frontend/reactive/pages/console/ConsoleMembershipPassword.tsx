import * as React from 'react'
import { MembershipPasswordStatus, changeMembershipPassword, getMembershipPasswordStatus } from '~api/console-site'
import { APIError } from '~util/fetch-util'
import { t } from '~util/i18n'
import * as Styled from './Console.styles'
import * as Form from './ConsoleSiteControls.styles'

export default function ConsoleMembershipPassword() {
  const [current, setCurrent] = React.useState<MembershipPasswordStatus>()
  const [role, setRole] = React.useState<number>()
  const [secret, setSecret] = React.useState('')
  const [busy, setBusy] = React.useState(false)
  const [notice, setNotice] = React.useState('')
  const [error, setError] = React.useState('')
  const prefix = 'console.join_password.'

  React.useEffect(() => {
    let live = true
    getMembershipPasswordStatus()
      .then(state => {
        if (!live) return
        setCurrent(state)
        if (state.choices.some(r => r.id === state.role_id)) setRole(state.role_id!)
      })
      .catch(err => {
        if (live && !(err instanceof APIError && err.status === 403)) setError(t(prefix + 'load_failed'))
      })
    return () => {
      live = false
    }
  }, [])

  const change = async (disable: boolean) => {
    if (busy || (!disable && (role === undefined || [...secret].length < 12))) return
    setBusy(true)
    setError('')
    setNotice('')
    try {
      await changeMembershipPassword(disable ? { action: 'disable' } : { action: 'replace', role_id: role!, password: secret })
      setSecret('')
      setCurrent(prev => prev && { ...prev, enabled: !disable, legacy: false, role_id: disable ? null : role! })
      if (disable) setRole(undefined)
      setNotice(t(prefix + (disable ? 'disabled' : 'saved')))
    } catch (e) {
      setError(e instanceof Error && e.message ? e.message : t(prefix + 'write_failed'))
    } finally {
      setBusy(false)
    }
  }
  if (!current)
    return error ? (
      <Styled.Notice role="alert" $kind="error">
        {error}
      </Styled.Notice>
    ) : null
  return (
    <Form.Section id="membership-password" disabled={busy}>
      <legend>{t(prefix + 'title')}</legend>
      <Styled.Desc>{t(prefix + (current.enabled ? 'active_hint' : 'inactive_hint'))}</Styled.Desc>
      {current.legacy && <Styled.Desc>{t(prefix + 'legacy_hint')}</Styled.Desc>}
      <Form.Pair>
        <Styled.Field>
          <Styled.Label htmlFor="membership-password-role">{t(prefix + 'role')}</Styled.Label>
          <Styled.Input
            as="select"
            id="membership-password-role"
            value={role ?? ''}
            onChange={e => setRole(e.target.value ? Number(e.target.value) : undefined)}
          >
            <option value="">{t(prefix + 'pick_role')}</option>
            {current.choices.map(r => (
              <option value={r.id} key={r.id}>
                {r.name}
              </option>
            ))}
          </Styled.Input>
        </Styled.Field>
        <Styled.Field>
          <Styled.Label htmlFor="membership-password-secret">{t(prefix + 'secret')}</Styled.Label>
          <Styled.Input
            id="membership-password-secret"
            type="password"
            value={secret}
            maxLength={512}
            autoComplete="new-password"
            onChange={e => setSecret(e.target.value)}
          />
        </Styled.Field>
      </Form.Pair>
      <Form.Controls>
        <Styled.Button type="button" disabled={role === undefined || [...secret].length < 12} onClick={() => void change(false)}>
          {t(prefix + (current.enabled ? 'rotate' : 'enable'))}
        </Styled.Button>
        {current.enabled && (
          <Styled.Button
            type="button"
            onClick={() => {
              if (window.confirm(t(prefix + 'confirm_disable'))) void change(true)
            }}
          >
            {t(prefix + 'disable')}
          </Styled.Button>
        )}
      </Form.Controls>
      {error && (
        <Styled.Notice role="alert" $kind="error">
          {error}
        </Styled.Notice>
      )}
      {notice && (
        <Styled.Notice role="status" $kind="ok">
          {notice}
        </Styled.Notice>
      )}
    </Form.Section>
  )
}
