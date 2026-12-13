import * as React from 'react'
import { useEffect, useState } from 'react'
import {
  CategoryOverride,
  CategorySettings,
  deletePageCat,
  getPageCat,
  listPageCats,
  PageCatDetail,
  PageCategory,
  savePageCat,
} from '~api/console-pagecats'
import useConstCallback from '~util/const-callback'
import { APIError } from '~util/fetch-util'
import { t } from '~util/i18n'
import * as Styled from './Console.styles'

const modes = {
  rating_mode: ['disabled', 'updown', 'stars'],
  create_tags: ['disabled', 'enabled'],
}

const ConsolePageCats: React.FC = () => {
  const [cats, setCats] = useState<PageCategory[]>([])
  const [loading, setLoading] = useState(true)
  const [selectedId, setSelectedId] = useState<number | null>(null)
  const [detail, setDetail] = useState<PageCatDetail | null>(null)
  const [roleId, setRoleId] = useState(0)
  const [grantsChanged, setGrantsChanged] = useState(false)
  const [saving, setSaving] = useState(false)
  const [notice, setNotice] = useState<{ kind: 'ok' | 'error'; text: string } | null>(null)

  const reload = useConstCallback(async () => {
    setLoading(true)
    try {
      setCats((await listPageCats()).categories)
    } catch {
      setNotice({ kind: 'error', text: t('console.pagecats.load_failed') })
    } finally {
      setLoading(false)
    }
  })

  useEffect(() => {
    reload()
  }, [reload])

  useEffect(() => {
    if (selectedId == null) return
    const controller = new AbortController()
    getPageCat(selectedId, controller.signal).then(
      data => {
        if (controller.signal.aborted) return
        setDetail(data)
        setRoleId(data.category.overrides[0]?.role_id ?? data.roles[0]?.id ?? 0)
        setGrantsChanged(false)
      },
      () => {
        if (controller.signal.aborted) return
        setSelectedId(null)
        setNotice({ kind: 'error', text: t('console.pagecats.load_failed') })
      },
    )
    return () => controller.abort()
  }, [selectedId])

  const pick = (id: number) => {
    if (saving || id === selectedId) return
    setDetail(null)
    setNotice(null)
    setSelectedId(id)
  }

  const form = detail?.category
  const update = (patch: Partial<PageCatDetail['category']>) => {
    if (detail) setDetail({ ...detail, category: { ...detail.category, ...patch } })
  }
  const set = (patch: Partial<CategorySettings>) => {
    if (form) update({ settings: { ...form.settings, ...patch } })
  }

  const grant = form?.overrides.find(o => o.role_id === roleId)
  const setPermission = (key: string, value: string) => {
    if (!form) return
    const next: CategoryOverride = {
      role_id: roleId,
      allow: (grant?.allow ?? []).filter(k => k !== key),
      deny: (grant?.deny ?? []).filter(k => k !== key),
    }
    if (value === 'allow' || value === 'deny') next[value].push(key)
    const overrides = form.overrides.filter(o => o.role_id !== roleId)
    if (next.allow.length || next.deny.length) overrides.push(next)
    update({ overrides })
    setGrantsChanged(true)
  }

  const submit = async (remove: boolean) => {
    if (saving || !detail || !form) return
    if (remove && (!form.id || !window.confirm(t('console.pagecats.delete_confirm')))) return
    if (!remove && !form.name.trim()) {
      setNotice({ kind: 'error', text: t('console.pagecats.bad_name') })
      return
    }
    setSaving(true)
    try {
      if (remove) {
        await deletePageCat(form.id)
      } else {
        await savePageCat({
          ...form,
          name: form.name.trim(),
          description: form.description.trim(),
          overrides: detail.may_grant && grantsChanged ? form.overrides : undefined,
        })
      }
      setSelectedId(null)
      setDetail(null)
      setNotice({ kind: 'ok', text: t(remove ? 'console.pagecats.deleted' : 'console.pagecats.saved') })
      await reload()
    } catch (error) {
      const fallback = t(remove ? 'console.pagecats.delete_failed' : 'console.pagecats.save_failed')
      setNotice({ kind: 'error', text: error instanceof APIError ? error.error || fallback : fallback })
    } finally {
      setSaving(false)
    }
  }

  return (
    <>
      <Styled.H1>{t('console.pagecats.title')}</Styled.H1>
      <Styled.Desc>{t('console.pagecats.desc')}</Styled.Desc>
      {notice && <Styled.Notice role="status" $kind={notice.kind === 'ok' ? 'ok' : undefined}>{notice.text}</Styled.Notice>}
      {loading ? (
        <Styled.Loading>{t('console.pagecats.loading')}</Styled.Loading>
      ) : (
        <div style={{ display: 'flex', flexWrap: 'wrap', gap: 24, alignItems: 'flex-start' }}>
          <div style={{ flex: '1 1 220px', minWidth: 0 }}>
            <Styled.Button disabled={saving} onClick={() => pick(0)} style={{ marginBottom: 12 }}>
              {t('console.pagecats.new_cat')}
            </Styled.Button>
            <Styled.Table>
              <tbody>
                {cats.map(c => (
                  <tr key={c.id}>
                    <td>
                      <button type="button" disabled={saving} aria-pressed={selectedId === c.id}
                        onClick={() => pick(c.id)}
                        style={{ cursor: 'pointer', background: 'none', color: 'inherit', padding: 0, border: 0,
                          textAlign: 'left', width: '100%', overflowWrap: 'anywhere', textDecoration: selectedId === c.id ? 'underline' : 'none' }}>
                        <strong>{c.name}</strong> {c.description}
                      </button>
                    </td>
                  </tr>
                ))}
              </tbody>
            </Styled.Table>
          </div>
          <div style={{ flex: '2 1 320px', minWidth: 0 }}>
            {selectedId == null ? (
              <Styled.Desc>{t('console.pagecats.pick_hint')}</Styled.Desc>
            ) : !detail || !form ? (
              <Styled.Loading>{t('console.pagecats.loading')}</Styled.Loading>
            ) : (
              <fieldset disabled={saving} style={{ margin: 0, padding: 0, border: 0, minWidth: 0 }}>
                <Styled.H1 style={{ fontSize: 18 }}>
                  {form.id ? t('console.pagecats.editing', { name: cats.find(c => c.id === form.id)?.name ?? form.name }) : t('console.pagecats.creating')}
                </Styled.H1>
                <Styled.Field>
                  <Styled.Label htmlFor="pc-name">{t('console.pagecats.name_label')}</Styled.Label>
                  <Styled.Input id="pc-name" value={form.name} onChange={e => update({ name: e.target.value })} />
                </Styled.Field>
                <Styled.Field>
                  <Styled.Label htmlFor="pc-desc">{t('console.pagecats.desc_label')}</Styled.Label>
                  <Styled.Input id="pc-desc" value={form.description} onChange={e => update({ description: e.target.value })}
                    placeholder={t('console.pagecats.desc_placeholder')} />
                </Styled.Field>
                <Styled.Field>
                  <Styled.Label>
                    <input type="checkbox" checked={form.settings.is_indexed} onChange={e => set({ is_indexed: e.target.checked })} />
                    {t('console.pagecats.indexed')}
                  </Styled.Label>
                </Styled.Field>
                {(['rating_mode', 'create_tags'] as const).map(k => (
                  <Styled.Field key={k}>
                    <Styled.Label htmlFor={'pc-' + k}>{t('console.site.' + k + '_label')}</Styled.Label>
                    <Styled.Input as="select" id={'pc-' + k} value={form.settings[k]} onChange={e => set({ [k]: e.target.value })}>
                      <option value="default">{t('console.pagecats.follow', {
                        value: t('console.pagecats.' + (modes[k].includes(detail.defaults[k]) ? detail.defaults[k] : k === 'rating_mode' ? 'updown' : 'disabled')),
                      })}</option>
                      {modes[k].map(mode => <option key={mode} value={mode}>{t('console.pagecats.' + mode)}</option>)}
                    </Styled.Input>
                  </Styled.Field>
                ))}
                <Styled.Field>
                  <Styled.Label htmlFor="pc-theme">{t('console.pagecats.theme')}</Styled.Label>
                  <Styled.Input as="select" id="pc-theme" value={form.settings.theme_id ?? ''}
                    onChange={e => set({ theme_id: e.target.value ? Number(e.target.value) : null })}>
                    <option value="">{t('console.pagecats.follow', {
                      value: detail.themes.find(th => th.id === detail.defaults.theme_id)?.name || t('console.pagecats.no_theme'),
                    })}</option>
                    {detail.themes.map(th => <option key={th.id} value={th.id}>{th.name}</option>)}
                  </Styled.Input>
                </Styled.Field>
                {(['nav_top', 'nav_side'] as const).map(k => (
                  <Styled.Field key={k}>
                    <Styled.Label htmlFor={'pc-' + k}>{t('console.pagecats.' + k)}</Styled.Label>
                    <Styled.Input id={'pc-' + k} value={form.settings[k]} placeholder={t('console.pagecats.nav_hint')}
                      onChange={e => set({ [k]: e.target.value })} />
                  </Styled.Field>
                ))}
                {detail.may_grant && roleId > 0 && (
                  <details style={{ marginBottom: 16 }}>
                    <summary>{t('console.pagecats.permissions', { count: form.overrides.length })}</summary>
                    <Styled.Field>
                      <Styled.Label htmlFor="pc-role">{t('console.pagecats.role')}</Styled.Label>
                      <Styled.Input as="select" id="pc-role" value={roleId} onChange={e => setRoleId(Number(e.target.value))}>
                        {detail.roles.map(role => (
                          <option key={role.id} value={role.id}>
                            {role.name || role.slug}{form.overrides.some(o => o.role_id === role.id) ? t('console.pagecats.custom') : ''}
                          </option>
                        ))}
                      </Styled.Input>
                    </Styled.Field>
                    <Styled.Table>
                      <tbody>
                        {detail.permissions.map(p => (
                          <tr key={p.key}>
                            <td><label htmlFor={'pc-' + p.key}>{p.description}</label></td>
                            <td>
                              <Styled.Input as="select" id={'pc-' + p.key}
                                value={grant?.deny.includes(p.key) ? 'deny' : grant?.allow.includes(p.key) ? 'allow' : 'inherit'}
                                onChange={e => setPermission(p.key, e.target.value)}>
                                <option value="inherit">{t('console.pagecats.inherit')}</option>
                                <option value="allow">{t('console.roles.state_allow')}</option>
                                <option value="deny">{t('console.roles.state_deny')}</option>
                              </Styled.Input>
                            </td>
                          </tr>
                        ))}
                      </tbody>
                    </Styled.Table>
                  </details>
                )}
                <div style={{ display: 'flex', gap: 12, marginTop: 8 }}>
                  <Styled.Button onClick={() => submit(false)}>
                    {saving ? t('console.pagecats.saving') : t('console.pagecats.save')}
                  </Styled.Button>
                  {form.id !== 0 && <Styled.Button onClick={() => submit(true)}>{t('console.pagecats.delete')}</Styled.Button>}
                </div>
              </fieldset>
            )}
          </div>
        </div>
      )}
    </>
  )
}

export default ConsolePageCats
