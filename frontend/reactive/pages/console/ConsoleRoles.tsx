import * as React from 'react'
import { useEffect, useRef, useState } from 'react'
import styled from 'styled-components'
import { Link, useLocation } from 'react-router-dom'
import { useConfigContext } from '~reactive/config'
import {
  ConsoleRole,
  ConsoleRoleCategory,
  deleteRole,
  deleteRoleCategory,
  listPermissions,
  listRoles,
  PermissionInfo,
  saveRole,
  saveRoleCategory,
} from '~api/console-roles'
import useConstCallback from '~util/const-callback'
import { t } from '~util/i18n'
import * as Styled from './Console.styles'
import { ConsoleRoleAppearance, emptyRoleAppearance } from './ConsoleRoleAppearance'

// 后端catalog分组键→展示分组名
const GROUP_ORDER = ['site', 'users', 'content', 'forum', 'other'] as const
const GROUP_OF: Record<string, (typeof GROUP_ORDER)[number]> = {
  admin: 'site',
  members: 'users',
  social: 'users',
  articles: 'content',
  forum: 'forum',
  tickets: 'other',
}

const groupLabel = (g: string) => t(`console.roles.group_${g}`)

const StaffOption = styled.label`
  display: grid;
  grid-template-columns: auto minmax(0, 1fr);
  align-items: center;
  gap: 3px 10px;
  min-height: 44px;
  padding: 10px 12px;
  border: 1px solid var(--line);
  border-radius: 10px;
  color: var(--ink);
  background: var(--wash);
  cursor: pointer;
  transition: background-color 150ms, border-color 150ms;
  &:has(:checked) { background: #eef3ff; border-color: #97b0ed; }
  &:has(:disabled) { cursor: default; }
  input { margin: 0; width: 17px; height: 17px; cursor: inherit; }
  small { grid-column: 2; color: var(--muted); font-size: 13px; }
`

const ConsoleRoles: React.FC = () => {
  const config = useConfigContext()
  const { search } = useLocation()
  const edit = new URLSearchParams(search).getAll('edit')
  const bookmark = edit.length === 1 ? edit[0] : ''
  const linkedRole = useRef('')
  const [roles, setRoles] = useState<ConsoleRole[]>([])
  const [categories, setCategories] = useState<ConsoleRoleCategory[]>([])
  const [categoryId, setCategoryId] = useState<number | null>(null)
  const [editingCategory, setEditingCategory] = useState<number | null>(null)
  const [categoryName, setCategoryName] = useState('')
  const [mayGrant, setMayGrant] = useState(false)
  const [staffDraft, setStaffDraft] = useState<boolean>()
  const [appearance, setAppearance] = useState(emptyRoleAppearance)
  const [appearanceChanged, setAppearanceChanged] = useState(false)
  const [indexDraft, setIndexDraft] = useState('')
  const [iconDraft, setIconDraft] = useState<File | null>()
  const [permissions, setPermissions] = useState<PermissionInfo[]>([])
  const [loading, setLoading] = useState(true)
  const [selectedId, setSelectedId] = useState<number | 'new' | null>(null)
  const [slug, setSlug] = useState('')
  const [name, setName] = useState('')
  const [description, setDescription] = useState('')
  const [permissionsEdited, setPermissionsEdited] = useState(false)
  const [checked, setChecked] = useState<Set<string>>(new Set())
  const [denied, setDenied] = useState<Set<string>>(new Set())
  const [saving, setSaving] = useState(false)
  const [notice, setNotice] = useState<{ kind: 'ok' | 'error'; text: string } | null>(null)

  const reload = useConstCallback(async () => {
    setLoading(true)
    try {
      const [r, p] = await Promise.all([listRoles(), listPermissions()])
      setRoles(r.roles)
      setCategories(r.categories)
      setMayGrant(r.may_grant)
      setPermissions(p.permissions)
    } catch {
      setNotice({ kind: 'error', text: t('console.roles.load_failed') })
    } finally {
      setLoading(false)
    }
  })

  useEffect(() => {
    reload()
  }, [reload])

  const selected: ConsoleRole | null =
    selectedId === 'new' ? null : roles.find(r => r.id === selectedId) || null

  const maySetStaff = mayGrant && (selectedId === 'new' || selected?.may_set_staff)

  const pick = useConstCallback((r: ConsoleRole) => {
    if (saving) return
    setSelectedId(r.id)
    setCategoryId(r.category_id)
    setSlug(r.slug)
    setName(r.name)
    setDescription(r.description)
    setStaffDraft(undefined)
    setAppearance(r.appearance ?? emptyRoleAppearance)
    setAppearanceChanged(false)
    setIndexDraft('')
    setIconDraft(undefined)
    setPermissionsEdited(false)
    setChecked(new Set(r.permissions))
    setDenied(new Set(r.deny || []))
    setNotice(null)
  })

  const startNew = useConstCallback(() => {
    if (saving) return
    setSelectedId('new')
    setCategoryId(null)
    setSlug('')
    setName('')
    setDescription('')
    setStaffDraft(undefined)
    setAppearance(emptyRoleAppearance)
    setAppearanceChanged(false)
    setIndexDraft('')
    setIconDraft(undefined)
    setPermissionsEdited(false)
    setChecked(new Set())
    setDenied(new Set())
    setNotice(null)
  })

  useEffect(() => {
    if (!bookmark) { linkedRole.current = ''; return }
    if (loading || saving || bookmark === linkedRole.current) return
    linkedRole.current = bookmark
    if (bookmark === 'new') {
      startNew()
      return
    }
    const id = /^[1-9][0-9]*$/.test(bookmark) ? Number(bookmark) : NaN
    if (!Number.isSafeInteger(id)) return
    const role = roles.find(r => r.id === id)
    if (role) pick(role)
  }, [bookmark, loading, saving, roles, startNew, pick])

  // 三态循环：未设置 → 允许 → 拒绝 → 未设置。拒绝优先于允许。
  const togglePerm = useConstCallback((key: string) => {
    setPermissionsEdited(true)
    if (denied.has(key)) {
      setDenied(prev => {
        const next = new Set(prev)
        next.delete(key)
        return next
      })
    } else if (checked.has(key)) {
      setChecked(prev => {
        const next = new Set(prev)
        next.delete(key)
        return next
      })
      setDenied(prev => new Set(prev).add(key))
    } else {
      setChecked(prev => new Set(prev).add(key))
    }
    setNotice(null)
  })

  const onSave = useConstCallback(async () => {
    if (saving) return
    if (slug.trim() !== selected?.slug && !/^[a-z0-9_]+$/.test(slug.trim())) {
      setNotice({ kind: 'error', text: t('console.roles.bad_slug') })
      return
    }
    if (!name.trim()) {
      setNotice({ kind: 'error', text: t('console.roles.bad_name') })
      return
    }
    if (indexDraft !== '' && (!/^\d+$/.test(indexDraft) || Number(indexDraft) > 2147483647)) {
      setNotice({ kind: 'error', text: t('console.role_appearance.bad_index') })
      return
    }
    setSaving(true)
    try {
      await saveRole({
        id: selectedId === 'new' ? undefined : (selectedId as number),
        category_id: categoryId,
        slug: slug.trim(),
        name: name.trim(),
        description: description.trim(),
        ...(maySetStaff && staffDraft !== undefined ? { is_staff: staffDraft } : {}),
        ...(appearanceChanged ? { appearance } : {}),
        ...(indexDraft !== '' ? { index: Number(indexDraft) } : {}),
        ...(mayGrant && permissionsEdited ? { permissions: [...checked], deny: [...denied] } : {}),
      }, iconDraft)
      setNotice({ kind: 'ok', text: t('console.roles.saved') })
      await reload()
      setSelectedId(null)
    } catch (e) {
      setNotice({ kind: 'error', text: e instanceof Error && e.message ? e.message : t('console.roles.save_failed') })
    } finally {
      setSaving(false)
    }
  })

  const onDelete = useConstCallback(async () => {
    if (selectedId === 'new' || selectedId == null || saving) return
    if (!window.confirm(t('console.roles.delete_confirm'))) return
    setSaving(true)
    try {
      await deleteRole(selectedId as number)
      setNotice({ kind: 'ok', text: t('console.roles.deleted') })
      await reload()
      setSelectedId(null)
    } catch {
      setNotice({ kind: 'error', text: t('console.roles.delete_failed') })
    } finally {
      setSaving(false)
    }
  })

  const onCategoryWrite = useConstCallback(async (remove: boolean) => {
    if (saving || (remove && editingCategory == null)) return
    if (!remove && !categoryName.trim()) {
      setNotice({ kind: 'error', text: t('console.roles.category_name_required') })
      return
    }
    if (remove && !window.confirm(t('console.roles.delete_category_confirm'))) return
    setSaving(true)
    try {
      if (remove && editingCategory != null) {
        await deleteRoleCategory(editingCategory)
        if (categoryId === editingCategory) setCategoryId(null)
      } else {
        await saveRoleCategory({ id: editingCategory ?? undefined, name: categoryName.trim() })
      }
      setEditingCategory(null)
      setCategoryName('')
      setNotice({ kind: 'ok', text: t(remove ? 'console.roles.deleted' : 'console.roles.saved') })
      await reload()
    } catch {
      setNotice({ kind: 'error', text: t(remove ? 'console.roles.delete_failed' : 'console.roles.save_failed') })
    } finally {
      setSaving(false)
    }
  })

  const levelRoles = roles.filter(r => r.is_level_role).sort((a, b) => a.level - b.level)
  const otherRoles = roles.filter(r => !r.is_level_role)

  const grouped = GROUP_ORDER.map(g => ({
    group: g,
    items: permissions.filter(p => (GROUP_OF[p.group] || 'other') === g),
  })).filter(g => g.items.length > 0)

  const isLevelRole = !!selected?.is_level_role
  const locked = isLevelRole || !!selected?.is_builtin

  return (
    <>
      <Styled.H1>{t('console.roles.title')}</Styled.H1>
      <Styled.Desc>{t('console.roles.desc')}</Styled.Desc>
      {notice && <Styled.Notice $kind={notice.kind === 'ok' ? 'ok' : undefined}>{notice.text}</Styled.Notice>}

      {loading ? (
        <Styled.Loading>{t('console.roles.loading')}</Styled.Loading>
      ) : (
        <Styled.Split>
          <div style={{ minWidth: 0 }}>
            <Styled.Button onClick={startNew} style={{ marginBottom: 12 }}>
              {t('console.roles.new_role')}
            </Styled.Button>
            <Styled.Field>
              <Styled.Label htmlFor="role-category-editor">{t('console.roles.categories_title')}</Styled.Label>
              <Styled.Input
                as="select"
                id="role-category-editor"
                value={editingCategory ?? ''}
                disabled={saving}
                onChange={e => {
                  const cat = categories.find(c => c.id === Number(e.target.value))
                  setEditingCategory(cat?.id ?? null)
                  setCategoryName(cat?.name ?? '')
                  setNotice(null)
                }}
              >
                <option value="">{t('console.roles.new_category')}</option>
                {categories.map(c => (
                  <option key={c.id} value={c.id}>
                    {t('console.roles.category_count', { name: c.name, count: c.roles })}
                  </option>
                ))}
              </Styled.Input>
              <Styled.Input
                value={categoryName}
                placeholder={t('console.roles.category_name')}
                aria-label={t('console.roles.category_name')}
                onChange={e => setCategoryName(e.target.value)}
                disabled={saving}
              />
              <div style={{ display: 'flex', flexWrap: 'wrap', gap: 8, marginTop: 8 }}>
                <Styled.Button onClick={() => onCategoryWrite(false)} disabled={saving || !categoryName.trim()}>
                  {t(editingCategory == null ? 'console.roles.new_category' : 'console.roles.rename_category')}
                </Styled.Button>
                {editingCategory != null && (
                  <Styled.Button onClick={() => onCategoryWrite(true)} disabled={saving}>
                    {t('console.roles.delete')}
                  </Styled.Button>
                )}
              </div>
            </Styled.Field>
            <Styled.Label>{t('console.roles.level_roles')}</Styled.Label>
            <Styled.Table>
              <tbody>
                {levelRoles.map(r => (
                  <tr
                    key={r.id}
                    onClick={() => pick(r)}
                    style={{
                      cursor: 'pointer',
                      background: selectedId === r.id ? '#f0f6ff' : undefined,
                    }}
                  >
                    <td>
                      <Styled.RowButton type="button"><strong>Lv{r.level}</strong></Styled.RowButton>
                      <span style={{ marginLeft: 8, color: 'var(--muted)' }}>{r.name}</span>
                      {r.has_management_grants && (
                        <span style={{ marginInlineStart: 6, fontSize: '.8rem', color: 'var(--muted)' }}>
                          {t('console.roles.management_badge')}
                        </span>
                      )}
                    </td>
                  </tr>
                ))}
              </tbody>
            </Styled.Table>
            <Styled.Label style={{ marginTop: 12 }}>{t('console.roles.other_roles')}</Styled.Label>
            <Styled.Table>
              <tbody>
                {otherRoles.map(r => (
                  <tr
                    key={r.id}
                    onClick={() => pick(r)}
                    style={{
                      cursor: 'pointer',
                      background: selectedId === r.id ? '#f0f6ff' : undefined,
                    }}
                  >
                    <td>
                      <Styled.RowButton type="button"><strong>{r.slug}</strong></Styled.RowButton>
                      <span style={{ marginLeft: 8, color: 'var(--muted)' }}>{r.name}</span>
                      {r.has_management_grants && (
                        <span style={{ marginInlineStart: 6, fontSize: '.8rem', color: 'var(--muted)' }}>
                          {t('console.roles.management_badge')}
                        </span>
                      )}
                    </td>
                  </tr>
                ))}
              </tbody>
            </Styled.Table>
          </div>

          <div style={{ flex: 1, minWidth: 0 }}>
            {selectedId == null ? (
              <Styled.Desc>{t('console.roles.pick_hint')}</Styled.Desc>
            ) : (
              <>
                <Styled.H1 style={{ fontSize: 18 }}>
                  {selectedId === 'new'
                    ? t('console.roles.creating')
                    : t('console.roles.editing', { name: selected?.name || '' })}
                </Styled.H1>
                {selected && config.user.staff && config.consoleTools?.includes('users') &&
                  !['everyone', 'registered'].includes(selected.slug) && (
                    <p><Link to={`/console/users?role=${selected.id}`}>{t('console.directory.role_members')}</Link></p>
                  )}

                <Styled.Field>
                  <Styled.Label htmlFor="role-slug">{t('console.roles.slug_label')}</Styled.Label>
                  <Styled.Input
                    id="role-slug"
                    value={slug}
                    disabled={saving || locked}
                    placeholder={t('console.roles.slug_example')}
                    onChange={e => setSlug(e.target.value)}
                  />
                  {isLevelRole && <Styled.Desc>{t('console.roles.level_slug_locked')}</Styled.Desc>}
                </Styled.Field>

                <Styled.Field>
                  <Styled.Label htmlFor="role-name">{t('console.roles.name_label')}</Styled.Label>
                  <Styled.Input id="role-name" value={name} onChange={e => setName(e.target.value)} />
                </Styled.Field>

                <Styled.Field>
                  <Styled.Label htmlFor="role-description">{t('console.roles.desc_label')}</Styled.Label>
                  <Styled.Input id="role-description" value={description} onChange={e => setDescription(e.target.value)} />
                </Styled.Field>

                <Styled.Field>
                  <Styled.Label htmlFor="role-category">{t('console.roles.category_label')}</Styled.Label>
                  <Styled.Input
                    as="select"
                    id="role-category"
                    value={categoryId ?? ''}
                    onChange={e => setCategoryId(e.target.value ? Number(e.target.value) : null)}
                    disabled={saving}
                  >
                    <option value="">{t('console.roles.no_category')}</option>
                    {categories.map(c => <option key={c.id} value={c.id}>{c.name}</option>)}
                  </Styled.Input>
                </Styled.Field>

                {selected && <Styled.Field>
                  <Styled.Label htmlFor="role-order">{t('console.role_appearance.order')}</Styled.Label>
                  <Styled.Input id="role-order" type="number" min={0} max={2147483647}
                    value={indexDraft || selected.index} disabled={saving || !selected.may_set_index}
                    onChange={e => setIndexDraft(e.target.value)} />
                  <Styled.Desc>{t('console.role_appearance.order_hint')}</Styled.Desc>
                </Styled.Field>}
                <ConsoleRoleAppearance key={selectedId} value={appearance}
                  onChange={next => { setAppearance(next); setAppearanceChanged(true) }}
                  icon={selected?.icon ?? ''} selectedIcon={iconDraft} onIcon={setIconDraft} disabled={saving} />

                {(maySetStaff || selected?.is_staff) && (
                  <Styled.Field>
                    <StaffOption>
                      <input
                        id="role-staff"
                        type="checkbox"
                        checked={staffDraft ?? selected?.is_staff ?? false}
                        disabled={saving || !maySetStaff}
                        aria-labelledby="role-staff-label"
                        aria-describedby="role-staff-hint"
                        onChange={event => {
                          const next = event.target.checked
                          setStaffDraft(next === !!selected?.is_staff ? undefined : next)
                          setNotice(null)
                        }}
                      />
                      <strong id="role-staff-label">{t('console.roles.staff')}</strong>
                      <small id="role-staff-hint">{t('console.roles.staff_hint')}</small>
                    </StaffOption>
                  </Styled.Field>
                )}

                <Styled.Desc style={{ marginBottom: 8 }}>
                  {t(mayGrant ? 'console.roles.tristate_hint' : 'console.roles.permissions_read_only')}
                </Styled.Desc>

                {grouped.map(g => (
                  <div key={g.group} style={{ marginBottom: 16 }}>
                    <Styled.Label>{groupLabel(g.group)}</Styled.Label>
                    <div style={{ display: 'flex', flexWrap: 'wrap', gap: '6px 16px' }}>
                      {g.items.map(p => {
                        const st = denied.has(p.key) ? 'deny' : checked.has(p.key) ? 'allow' : 'unset'
                        const labelKey = `console.perm-${p.key}`
                        const label = t(labelKey)
                        return (
                          <label
                            key={p.key}
                            style={{ fontSize: 14, display: 'flex', gap: 6, alignItems: 'center', cursor: 'pointer' }}
                            title={`${p.key} — ${t(`console.roles.state_${st}`)}`}
                          >
                            <button
                              type="button"
                              disabled={saving || !mayGrant}
                              onClick={() => togglePerm(p.key)}
                              title={t(`console.roles.state_${st}`)}
                              style={{
                                width: 18, height: 18, padding: 0, cursor: 'pointer',
                                display: 'inline-flex', alignItems: 'center', justifyContent: 'center',
                                fontSize: 13, fontWeight: 'bold', lineHeight: 1,
                                border: '1px solid #999', borderRadius: 3, background: '#fff',
                                color: st === 'allow' ? '#1a7f37' : st === 'deny' ? '#cf222e' : '#ccc',
                              }}
                            >
                              {st === 'allow' ? '✓' : st === 'deny' ? '✕' : ''}
                            </button>
                            {label === labelKey ? p.description : label}
                          </label>
                        )
                      })}
                    </div>
                  </div>
                ))}

                <div style={{ display: 'flex', gap: 12, marginTop: 8 }}>
                  <Styled.Button onClick={onSave} disabled={saving}>
                    {saving ? t('console.roles.saving') : t('console.roles.save')}
                  </Styled.Button>
                  {selectedId !== 'new' && (
                    <Styled.Button
                      onClick={onDelete}
                      disabled={saving || locked}
                      title={isLevelRole ? t('console.roles.level_delete_locked') : undefined}
                      style={{ background: locked ? '#ccc' : '#a33' }}
                    >
                      {t('console.roles.delete')}
                    </Styled.Button>
                  )}
                </div>
              </>
            )}
          </div>
        </Styled.Split>
      )}
    </>
  )
}

export default ConsoleRoles
