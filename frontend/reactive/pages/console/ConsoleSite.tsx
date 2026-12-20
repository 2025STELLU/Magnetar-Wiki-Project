import * as React from 'react'
import { useEffect, useState } from 'react'
import { getSiteSettings, saveSiteSettings, SiteSettingsData, SiteSettingsResponse } from '~api/console-site'
import useConstCallback from '~util/const-callback'
import { APIError } from '~util/fetch-util'
import { t } from '~util/i18n'
import * as Styled from './Console.styles'
import ConsoleSiteIcons from './ConsoleSiteIcons'
import ConsoleMembershipPassword from './ConsoleMembershipPassword'

const emptyForm: SiteSettingsData = {
  slug: '',
  title: '',
  headline: '',
  domain: '',
  media_domain: '',
  home_page: '',
  footer_license: '',
  signup_notice: '',
  password_help: '',
  email_policy: '',
  language: '',
  time_zone: '',
  theme_id: null,
  system_theme_id: null,
  rating_mode: '',
  create_tags: '',
}

const ConsoleSite: React.FC = () => {
  const [form, setForm] = useState<SiteSettingsData>(emptyForm)
  const [saved, setSaved] = useState<SiteSettingsData>(emptyForm)
  const dirty = (Object.keys(form) as (keyof SiteSettingsData)[]).some(key => saved[key] !== form[key])
  const [meta, setMeta] = useState<SiteSettingsResponse | null>(null)
  const [loading, setLoading] = useState(true)
  const [saving, setSaving] = useState(false)
  const [error, setError] = useState<string | null>(null)
  const [notice, setNotice] = useState<string | null>(null)

  useEffect(() => {
    let live = true
    getSiteSettings()
      .then(resp => {
        if (live) {
          const { icon, auth_icon, ...site } = resp.site
          const initial = {
            ...site,
            ...resp.settings,
            default_role_id: resp.roles?.default_role_id,
            verified_role_id: resp.roles?.verified_role_id,
          }
          setSaved(initial)
          setForm(initial)
          setMeta(resp)
        }
      })
      .catch(() => {
        if (live) setError(t('console.site.load_failed'))
      })
      .finally(() => {
        if (live) setLoading(false)
      })
    return () => {
      live = false
    }
  }, [])

  const set = useConstCallback((key: keyof SiteSettingsData, value: string | number | null) => {
    setForm(prev => ({ ...prev, [key]: value }))
    setNotice(null)
  })

  const onSave = useConstCallback(async () => {
    if (saving || !meta) return
    setSaving(true)
    setError(null)
    setNotice(null)
    try {
      const { default_role_id, verified_role_id, ...settings } = form
      const resp = await saveSiteSettings({
        ...settings,
        default_role_id: meta.roles && default_role_id !== meta.roles.default_role_id ? default_role_id : undefined,
        verified_role_id: meta.roles && verified_role_id !== meta.roles.verified_role_id ? verified_role_id : undefined,
      })
      if (meta.roles) {
        setMeta({
          ...meta,
          roles: { ...meta.roles, default_role_id: default_role_id ?? null, verified_role_id: verified_role_id ?? null },
        })
      }
      setSaved(form)
      if (resp.warning) {
        setNotice(resp.warning)
      } else {
        setNotice(t('console.site.saved'))
      }
    } catch (e) {
      setError(e instanceof APIError && e.message ? e.message : t('console.site.save_failed'))
    } finally {
      setSaving(false)
    }
  })

  if (loading) return <Styled.Loading>{t('console.site.loading')}</Styled.Loading>

  const address = (key: 'slug' | 'domain' | 'media_domain') => (
    <Styled.Field>
      <Styled.Label htmlFor={'site-' + key}>{t('console.site.' + key + '_label')}</Styled.Label>
      <Styled.Input
        id={'site-' + key}
        value={form[key]}
        readOnly={!meta?.can_change_addresses}
        aria-describedby={!meta?.can_change_addresses ? 'site-address-note' : undefined}
        onChange={e => set(key, e.target.value)}
      />
    </Styled.Field>
  )

  const optionalId = (v: string) => (v === '' ? null : Number(v))

  const roleSelect = (key: 'default_role_id' | 'verified_role_id', label: string) => {
    if (!meta?.roles) return null
    const id = form[key] ?? null
    const options = meta.roles.choices
    return (
      <Styled.Field>
        <Styled.Label htmlFor={key}>{label}</Styled.Label>
        <Styled.Input as="select" id={key} value={id ?? ''} onChange={e => set(key, optionalId(e.target.value))}>
          <option value="">{t('console.site.no_role')}</option>
          {id !== null && !options.some(role => role.id === id) && (
            <option value={id} disabled>
              {t('console.site.unavailable_role', { id })}
            </option>
          )}
          {options.map(role => (
            <option key={role.id} value={role.id}>
              {role.name}
            </option>
          ))}
        </Styled.Input>
      </Styled.Field>
    )
  }

  return (
    <>
      <Styled.H1>{t('console.site.title')}</Styled.H1>
      <Styled.Desc>{t('console.site.desc')}</Styled.Desc>
      {!meta && error && <Styled.Notice>{error}</Styled.Notice>}
      {meta && (
        <>
          <ConsoleSiteIcons initial={{ icon: meta.site.icon, auth_icon: meta.site.auth_icon }} />
          {meta.roles && <ConsoleMembershipPassword />}
          <Styled.SettingsFields disabled={saving}>
            {!meta.can_change_addresses && (
              <Styled.Desc id="site-address-note">
                <i aria-hidden="true" className="fas fa-lock" /> {t('console.site.address_note')}
              </Styled.Desc>
            )}
            <Styled.SettingsSection>
              <legend>{t('console.site.group_basic')}</legend>
              {address('slug')}
              <Styled.Field>
                <Styled.Label htmlFor="site-title">{t('console.site.title_label')}</Styled.Label>
                <Styled.Input id="site-title" value={form.title} onChange={e => set('title', e.target.value)} />
              </Styled.Field>
              <Styled.Field>
                <Styled.Label htmlFor="site-headline">{t('console.site.headline_label')}</Styled.Label>
                <Styled.Input id="site-headline" value={form.headline} onChange={e => set('headline', e.target.value)} />
              </Styled.Field>
              {address('domain')}
              {address('media_domain')}
              <Styled.Field>
                <Styled.Label htmlFor="site-home_page">{t('console.site.home_page_label')}</Styled.Label>
                <Styled.Input id="site-home_page" value={form.home_page} onChange={e => set('home_page', e.target.value)} />
              </Styled.Field>
            </Styled.SettingsSection>
            <Styled.SettingsSection>
              <legend>{t('console.site.group_appearance')}</legend>
              <Styled.Field>
                <Styled.Label htmlFor="site-theme">{t('console.site.theme_label')}</Styled.Label>
                <Styled.Input
                  id="site-theme"
                  as="select"
                  value={form.theme_id === null ? '' : String(form.theme_id)}
                  onChange={e => set('theme_id', optionalId(e.target.value))}
                >
                  <option value="">{t('console.site.no_theme')}</option>
                  {(meta?.themes ?? []).map(th => (
                    <option key={th.id} value={th.id}>
                      {th.name}
                    </option>
                  ))}
                </Styled.Input>
              </Styled.Field>
              <Styled.Field>
                <Styled.Label htmlFor="site-system_theme">{t('console.site.system_theme_label')}</Styled.Label>
                <Styled.Input
                  id="site-system_theme"
                  as="select"
                  value={form.system_theme_id === null ? '' : String(form.system_theme_id)}
                  onChange={e => set('system_theme_id', optionalId(e.target.value))}
                >
                  <option value="">{t('console.site.no_theme')}</option>
                  {(meta?.themes ?? []).map(th => (
                    <option key={th.id} value={th.id}>
                      {th.name}
                    </option>
                  ))}
                </Styled.Input>
              </Styled.Field>
              <Styled.Field>
                <Styled.Label htmlFor="site-footer_license">{t('console.site.footer_license_label')}</Styled.Label>
                <Styled.Input id="site-footer_license" value={form.footer_license} onChange={e => set('footer_license', e.target.value)} />
              </Styled.Field>
            </Styled.SettingsSection>
            <Styled.SettingsSection>
              <legend>{t('console.site.group_content')}</legend>
              <Styled.Field>
                <Styled.Label htmlFor="site-signup_notice">{t('console.site.signup_notice_label')}</Styled.Label>
                <Styled.Input
                  id="site-signup_notice"
                  as="textarea"
                  rows={3}
                  value={form.signup_notice}
                  onChange={e => set('signup_notice', e.target.value)}
                />
              </Styled.Field>
              <Styled.Field>
                <Styled.Label htmlFor="site-password_help">{t('console.site.password_help_label')}</Styled.Label>
                <Styled.Input
                  id="site-password_help"
                  as="textarea"
                  rows={3}
                  value={form.password_help}
                  onChange={e => set('password_help', e.target.value)}
                />
              </Styled.Field>
            </Styled.SettingsSection>
            <Styled.SettingsSection>
              <legend>{t('console.site.group_policy')}</legend>
              <Styled.Field>
                <Styled.Label htmlFor="site-email_policy">{t('console.site.email_policy_label')}</Styled.Label>
                <Styled.Input id="site-email_policy" as="select" value={form.email_policy} onChange={e => set('email_policy', e.target.value)}>
                  {(meta?.email_policies ?? []).map(p => (
                    <option key={p} value={p}>
                      {p}
                    </option>
                  ))}
                </Styled.Input>
              </Styled.Field>
              {roleSelect('default_role_id', t('console.site.default_role_label'))}
              {roleSelect('verified_role_id', t('console.site.verified_role_label'))}
              <Styled.Field>
                <Styled.Label htmlFor="site-language">{t('console.site.language_label')}</Styled.Label>
                <Styled.Input id="site-language" as="select" value={form.language} onChange={e => set('language', e.target.value)}>
                  {(meta?.languages ?? []).map(l => (
                    <option key={l.tag} value={l.tag}>
                      {l.name}
                    </option>
                  ))}
                </Styled.Input>
              </Styled.Field>
              <Styled.Field>
                <Styled.Label htmlFor="site-time_zone">{t('console.site.time_zone_label')}</Styled.Label>
                <Styled.Input id="site-time_zone" value={form.time_zone} onChange={e => set('time_zone', e.target.value)} />
              </Styled.Field>
            </Styled.SettingsSection>
            <Styled.SettingsSection>
              <legend>{t('console.site.group_features')}</legend>
              <Styled.Field>
                <Styled.Label htmlFor="site-rating_mode">{t('console.site.rating_mode_label')}</Styled.Label>
                <Styled.Input id="site-rating_mode" as="select" value={form.rating_mode} onChange={e => set('rating_mode', e.target.value)}>
                  {(meta?.rating_modes ?? []).map(m => (
                    <option key={m} value={m}>
                      {m}
                    </option>
                  ))}
                </Styled.Input>
              </Styled.Field>
              <Styled.Field>
                <Styled.Label htmlFor="site-create_tags">{t('console.site.create_tags_label')}</Styled.Label>
                <Styled.Input id="site-create_tags" as="select" value={form.create_tags} onChange={e => set('create_tags', e.target.value)}>
                  {(meta?.tag_modes ?? []).map(m => (
                    <option key={m} value={m}>
                      {m}
                    </option>
                  ))}
                </Styled.Input>
              </Styled.Field>
            </Styled.SettingsSection>
          </Styled.SettingsFields>
          <Styled.ActionBar>
            {error && <Styled.Notice>{error}</Styled.Notice>}
            {notice && <Styled.Notice $kind="ok">{notice}</Styled.Notice>}
            {dirty && <span role="status">{t('console.shell.unsaved')}</span>}
            {dirty && (
              <Styled.RowButton
                type="button"
                disabled={saving}
                onClick={() => {
                  setForm(saved)
                  setError(null)
                  setNotice(null)
                }}
              >
                {t('console.shell.discard')}
              </Styled.RowButton>
            )}
            <Styled.Button onClick={onSave} disabled={saving}>
              {saving ? t('console.site.saving') : t('console.site.save')}
            </Styled.Button>
          </Styled.ActionBar>
        </>
      )}
    </>
  )
}

export default ConsoleSite
