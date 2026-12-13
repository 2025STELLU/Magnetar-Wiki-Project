import * as React from 'react'
import { useEffect, useState } from 'react'
import { ConsoleUserEntry } from '~api/console'
import { getMemberDetails, MemberChange, MemberDetails, Restriction, updateMember } from '~api/console-users'
import { t } from '~util/i18n'
import * as Styled from './Console.styles'

type Submit = (change: MemberChange, label: string) => void

function localDate(value: string | null) {
  if (!value) return ''
  const date = new Date(value)
  return new Date(date.getTime() - date.getTimezoneOffset() * 60000).toISOString().slice(0, 16)
}

const RestrictionEditor: React.FC<{ row: Restriction; global?: boolean; submit: Submit }> = ({ row, global, submit }) => {
  const [until, setUntil] = useState(localDate(row.enabled ? row.until : null))
  const [reason, setReason] = useState(row.reason || '')
  const label = t(`console.users.restrict_${row.kind}`)
  const apply = (enabled: boolean) => {
    const end = enabled && until ? new Date(until) : null
    if (end && (!Number.isFinite(end.getTime()) || end.getTime() <= Date.now())) {
      window.alert(t('console.users.future'))
      return
    }
    submit(
      { action: row.kind, enabled, until: end?.toISOString(), reason: enabled && !global ? reason : undefined },
      t(enabled ? 'console.users.apply_named' : 'console.users.lift_named', { action: label }),
    )
  }
  return (
    <Styled.Field>
      <details>
        <summary>
          {label} ·{' '}
          {row.enabled
            ? row.until
              ? t('console.users.until_date', { date: new Date(row.until).toLocaleString() })
              : t('console.users.indefinite')
            : t('console.users.not_restricted')}
        </summary>
        <Styled.Label>
          {t('console.users.until')}
          <Styled.Input type="datetime-local" value={until} onChange={e => setUntil(e.target.value)} />
        </Styled.Label>
        {!global && (
          <Styled.Label>
            {t('console.users.reason')}
            <Styled.Input value={reason} onChange={e => setReason(e.target.value)} />
          </Styled.Label>
        )}
        <Styled.Button type="button" onClick={() => apply(true)}>
          {t(row.enabled ? 'console.users.modify' : 'console.users.apply')}
        </Styled.Button>
        {row.enabled && (
          <Styled.Button type="button" onClick={() => apply(false)}>
            {t('console.users.lift')}
          </Styled.Button>
        )}
      </details>
    </Styled.Field>
  )
}

interface Props {
  user: ConsoleUserEntry
  busy: boolean
  setBusy: (busy: boolean) => void
  onProfile: (name: string) => void
}

const ConsoleMember: React.FC<Props> = ({ user, busy, setBusy, onProfile }) => {
  const [details, setDetails] = useState<MemberDetails | null>(null)
  const [notice, setNotice] = useState<{ ok: boolean; text: string } | null>(null)
  const [loading, setLoading] = useState(true)
  const [revision, setRevision] = useState(0)

  useEffect(() => {
    let current = true
    setLoading(true)
    getMemberDetails(user.id)
      .then(data => {
        if (current) setDetails(data)
      })
      .catch(() => {
        if (current) {
          setDetails(null)
          setNotice({ ok: false, text: t(revision ? 'console.users.refresh_failed' : 'console.users.detail_failed') })
        }
      })
      .finally(() => {
        if (current) setLoading(false)
      })
    return () => {
      current = false
    }
  }, [user.id, revision])

  const submit: Submit = async (change, label) => {
    if (busy || loading || !window.confirm(t('console.users.confirm', { name: user.username, action: label }))) return
    setBusy(true)
    setNotice(null)
    try {
      await updateMember(user.id, change)
      if (change.action === 'profile') onProfile(change.display_name.trim())
      setNotice({ ok: true, text: t('console.users.changed') })
      setLoading(true)
      setRevision(n => n + 1)
    } catch {
      setNotice({ ok: false, text: t('console.users.save_failed') })
    } finally {
      setBusy(false)
    }
  }

  return (
    <>
      <Styled.Desc>
        <a href={`/-/admin/users/${user.id}`}>{t('console.users.legacy')}</a>
      </Styled.Desc>
      {notice && (
        <Styled.Notice role="status" $kind={notice.ok ? 'ok' : 'error'}>
          {notice.text}
        </Styled.Notice>
      )}
      {loading && <Styled.Loading>{t('console.users.detail_loading')}</Styled.Loading>}
      {details && (
        <fieldset disabled={busy || loading} style={{ border: 0, padding: 0, margin: 0, minWidth: 0 }}>
          {details.roles.length > 0 && (
            <details>
              <summary>{t('console.users.roles')}</summary>
              <Styled.Table>
                <tbody>
                  {details.roles.map(role => (
                    <tr key={role.id}>
                      <td>{role.name}</td>
                      <td>
                        <Styled.Button
                          type="button"
                          onClick={() =>
                            submit(
                              { action: 'role', role_id: role.id, enabled: !role.held },
                              t(role.held ? 'console.users.remove_named' : 'console.users.grant_named', { role: role.name }),
                            )
                          }
                        >
                          {t(role.held ? 'console.users.remove' : 'console.users.grant')}
                        </Styled.Button>
                      </td>
                    </tr>
                  ))}
                </tbody>
              </Styled.Table>
            </details>
          )}
          {details.sanctions.length > 0 && (
            <details>
              <summary>{t('console.users.sanctions')}</summary>
              {details.sanctions.map(row => (
                <RestrictionEditor key={JSON.stringify(row)} row={row} submit={submit} />
              ))}
            </details>
          )}
          {details.account && (
            <details>
              <summary>{t('console.users.account')}</summary>
              <Styled.Desc>{t('console.users.account_note')}</Styled.Desc>
              <form
                key={JSON.stringify([details.account.display_name, details.account.bio])}
                onSubmit={e => {
                  e.preventDefault()
                  const values = new FormData(e.currentTarget)
                  submit(
                    { action: 'profile', display_name: String(values.get('display_name')), bio: String(values.get('bio')) },
                    t('console.users.save_profile'),
                  )
                }}
              >
                <Styled.Field>
                  <Styled.Label>
                    {t('console.users.display_name')}
                    <Styled.Input name="display_name" defaultValue={details.account.display_name} maxLength={150} />
                  </Styled.Label>
                  <Styled.Label>
                    {t('console.users.bio')}
                    <textarea name="bio" defaultValue={details.account.bio} rows={4} style={{ width: '100%' }} />
                  </Styled.Label>
                  <Styled.Button type="submit">{t('console.users.save_profile')}</Styled.Button>
                </Styled.Field>
              </form>
              {details.account.restrictions.map(row => (
                <RestrictionEditor key={JSON.stringify(row)} row={row} global submit={submit} />
              ))}
            </details>
          )}
        </fieldset>
      )}
    </>
  )
}
export default ConsoleMember
