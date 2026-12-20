import * as React from 'react'
import { useEffect, useRef, useState } from 'react'
import { useLocation } from 'react-router-dom'
import { EMPTY_NAME_STYLE, getUserNameStyle, NameStyleConfig, saveUserNameStyle } from '~api/console'
import { ConsoleMemberSelection, getMemberSelection } from '~api/console-users'
import useConstCallback from '~util/const-callback'
import { t } from '~util/i18n'
import { nameStyleProps } from '~util/user-view'
import * as Styled from './Console.styles'
import ConsoleMember from './ConsoleMember'
import ConsoleUserDirectory from './ConsoleUserDirectory'

const DIRECTIONS = ['to right', 'to left', 'to top', 'to bottom', 'to top right', 'to bottom right', 'to bottom left', 'to top left']

const ConsoleUsers: React.FC = () => {
  const { search } = useLocation()
  const userIDs = new URLSearchParams(search).getAll('id')
  const rawUser = userIDs.length === 1 ? userIDs[0] : ''
  const linkedID = /^[1-9][0-9]*$/.test(rawUser) ? Number(rawUser) : NaN
  const [revision, setRevision] = useState(0)
  const [selected, setSelected] = useState<ConsoleMemberSelection | null>(null)
  const [style, setStyle] = useState<NameStyleConfig>({ ...EMPTY_NAME_STYLE })
  const [useGradient, setUseGradient] = useState(false)
  const [styleLoading, setStyleLoading] = useState(false)
  const [saving, setSaving] = useState(false)
  const [notice, setNotice] = useState<{ kind: 'ok' | 'error'; text: string } | null>(null)
  const [memberBusy, setMemberBusy] = useState(false)
  const [styleLoaded, setStyleLoaded] = useState(false)
  const request = useRef(0)

  const pickUser = useConstCallback((u: ConsoleMemberSelection) => {
    if (saving || memberBusy || (selected?.id === u.id && styleLoaded)) return
    const id = ++request.current
    setStyleLoaded(false)
    setSelected(u)
    setNotice(null)
    setStyleLoading(true)
    getUserNameStyle(u.id)
      .then(resp => {
        if (request.current !== id) return
        setStyleLoaded(true)
        const s = resp.style || { ...EMPTY_NAME_STYLE }
        setStyle(s)
        setUseGradient(!!(s.gradient_from && s.gradient_to))
      })
      .catch(() => {
        if (request.current === id) setNotice({ kind: 'error', text: t('console.users.load_failed') })
      })
      .finally(() => {
        if (request.current === id) setStyleLoading(false)
      })
  })

  useEffect(() => {
    if (!Number.isSafeInteger(linkedID)) return
    const controller = new AbortController()
    const generation = ++request.current
    // Never leave another account's live form visible under a new bookmark.
    setSelected(null)
    setStyleLoading(false)
    setStyleLoaded(false)
    setNotice(null)
    getMemberSelection(linkedID, controller.signal)
      .then(user => {
        if (!controller.signal.aborted && request.current === generation && user.id === linkedID) pickUser(user)
      })
      .catch(() => {
        if (!controller.signal.aborted && request.current === generation) {
          setNotice({ kind: 'error', text: t('console.users.detail_failed') })
        }
      })
    return () => controller.abort()
  }, [linkedID, pickUser])

  const set = useConstCallback((patch: Partial<NameStyleConfig>) => {
    setStyle(prev => ({ ...prev, ...patch }))
    setNotice(null)
  })

  const onSave = useConstCallback(async () => {
    if (!selected || saving || memberBusy || !styleLoaded) return
    const payload = useGradient ? style : { ...style, gradient_from: '', gradient_to: '', gradient_direction: '' }
    setSaving(true)
    try {
      await saveUserNameStyle(selected.id, payload)
      setNotice({ kind: 'ok', text: t('console.users.saved') })
    } catch {
      setNotice({ kind: 'error', text: t('console.users.save_failed') })
    } finally {
      setSaving(false)
    }
  })

  const onClear = useConstCallback(async () => {
    if (!selected || saving || memberBusy || !styleLoaded) return
    setSaving(true)
    try {
      await saveUserNameStyle(selected.id, { ...EMPTY_NAME_STYLE })
      setStyle({ ...EMPTY_NAME_STYLE })
      setUseGradient(false)
      setNotice({ kind: 'ok', text: t('console.users.cleared') })
    } catch {
      setNotice({ kind: 'error', text: t('console.users.save_failed') })
    } finally {
      setSaving(false)
    }
  })

  const previewName = selected ? selected.display_name || selected.username : ''

  return (
    <>
      <Styled.H1>{t('console.users.title')}</Styled.H1>
      <Styled.Desc>{t('console.users.desc')}</Styled.Desc>
      {notice && <Styled.Notice $kind={notice.kind === 'ok' ? 'ok' : undefined}>{notice.text}</Styled.Notice>}

      <ConsoleUserDirectory disabled={saving || memberBusy} selectedId={selected?.id} revision={revision} select={pickUser} />

      {selected && (
        <>
          <Styled.H1 style={{ fontSize: 18, marginTop: 8 }}>{t('console.users.editing', { name: selected.username })}</Styled.H1>
          <ConsoleMember
            key={selected.id}
            user={selected}
            busy={saving || memberBusy}
            setBusy={setMemberBusy}
            {...{ onIdentityChanged: (change: { action: string; value?: string }) => {
              if (change.action === 'username' && change.value) setSelected({ ...selected, username: change.value })
              setRevision(n => n + 1)
            } }}
            onProfile={display_name => {
              setSelected({ ...selected, display_name })
              setRevision(n => n + 1)
            }}
          />
          {styleLoading ? (
            <Styled.Loading>{t('console.users.loading')}</Styled.Loading>
          ) : (
            styleLoaded && (
              <>
                <Styled.Field>
                  <Styled.Label>{t('console.users.preview_label')}</Styled.Label>
                  <div style={{ fontSize: 28, fontWeight: 700, padding: '12px 0' }}>
                    <span style={nameStyleProps(useGradient ? style : { ...style, gradient_from: '', gradient_to: '' })}>{previewName}</span>
                  </div>
                </Styled.Field>

                <Styled.Field>
                  <Styled.Label>{t('console.users.font_label')}</Styled.Label>
                  <Styled.Input
                    value={style.font_family}
                    placeholder={t('console.users.font_placeholder')}
                    onChange={e => set({ font_family: e.target.value })}
                  />
                </Styled.Field>

                <Styled.Field>
                  <Styled.Label>{t('console.users.color_label')}</Styled.Label>
                  <div style={{ display: 'flex', gap: 8, alignItems: 'center' }}>
                    <input
                      type="color"
                      value={/^#[0-9a-fA-F]{6}$/.test(style.color) ? style.color : '#000000'}
                      onChange={e => set({ color: e.target.value })}
                    />
                    <Styled.Input
                      value={style.color}
                      placeholder="#rrggbb"
                      maxLength={7}
                      style={{ maxWidth: 140 }}
                      onChange={e => set({ color: e.target.value })}
                    />
                  </div>
                </Styled.Field>

                <Styled.Field>
                  <label style={{ fontSize: 14, display: 'flex', gap: 8, alignItems: 'center', cursor: 'pointer' }}>
                    <input type="checkbox" checked={useGradient} onChange={e => setUseGradient(e.target.checked)} />
                    {t('console.users.gradient_label')}
                  </label>
                </Styled.Field>

                {useGradient && (
                  <>
                    <Styled.Field>
                      <Styled.Label>{t('console.users.gradient_from')}</Styled.Label>
                      <div style={{ display: 'flex', gap: 8, alignItems: 'center' }}>
                        <input
                          type="color"
                          value={/^#[0-9a-fA-F]{6}$/.test(style.gradient_from) ? style.gradient_from : '#000000'}
                          onChange={e => set({ gradient_from: e.target.value })}
                        />
                        <Styled.Input
                          value={style.gradient_from}
                          placeholder="#rrggbb"
                          maxLength={7}
                          style={{ maxWidth: 140 }}
                          onChange={e => set({ gradient_from: e.target.value })}
                        />
                      </div>
                    </Styled.Field>
                    <Styled.Field>
                      <Styled.Label>{t('console.users.gradient_to')}</Styled.Label>
                      <div style={{ display: 'flex', gap: 8, alignItems: 'center' }}>
                        <input
                          type="color"
                          value={/^#[0-9a-fA-F]{6}$/.test(style.gradient_to) ? style.gradient_to : '#000000'}
                          onChange={e => set({ gradient_to: e.target.value })}
                        />
                        <Styled.Input
                          value={style.gradient_to}
                          placeholder="#rrggbb"
                          maxLength={7}
                          style={{ maxWidth: 140 }}
                          onChange={e => set({ gradient_to: e.target.value })}
                        />
                      </div>
                    </Styled.Field>
                    <Styled.Field>
                      <Styled.Label>{t('console.users.gradient_direction')}</Styled.Label>
                      <select
                        value={style.gradient_direction || 'to right'}
                        onChange={e => set({ gradient_direction: e.target.value })}
                        style={{ padding: '8px 10px', fontSize: 14 }}
                      >
                        {DIRECTIONS.map(d => (
                          <option key={d} value={d}>
                            {t(`console.users.dir_${d.replace(/ /g, '_')}`)}
                          </option>
                        ))}
                      </select>
                    </Styled.Field>
                  </>
                )}

                <div style={{ display: 'flex', gap: 12 }}>
                  <Styled.Button onClick={onSave} disabled={saving || memberBusy}>
                    {saving ? t('console.users.saving') : t('console.users.save')}
                  </Styled.Button>
                  <Styled.Button onClick={onClear} disabled={saving || memberBusy} style={{ background: '#999' }}>
                    {t('console.users.clear')}
                  </Styled.Button>
                </div>
              </>
            )
          )}
        </>
      )}
    </>
  )
}

export default ConsoleUsers
