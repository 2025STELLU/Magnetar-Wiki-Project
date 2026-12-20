import * as React from 'react'
import { useEffect, useState } from 'react'
import { activateTheme, checkUpdate, getThemes, ThemeInfo, ThemesResponse } from '~api/console-themes'
import useConstCallback from '~util/const-callback'
import { t } from '~util/i18n'
import styled from 'styled-components'
import * as Styled from './Console.styles'
import ThemeGallery from './ThemeGallery'

const ConsoleThemes: React.FC = () => {
  const [themes, setThemes] = useState<ThemeInfo[]>([])
  const [update, setUpdate] = useState<ThemesResponse['update'] | null>(null)
  const [isSuperuser, setIsSuperuser] = useState(false)
  const [loading, setLoading] = useState(true)
  const [active, setActive] = useState<string | number>('dawn')
  const [activating, setActivating] = useState<number | string | null>(null)
  const [checking, setChecking] = useState(false)
  const [error, setError] = useState<string | null>(null)
  const [notice, setNotice] = useState<string | null>(null)

  useEffect(() => {
    let live = true
    getThemes()
      .then(resp => {
        if (live) {
          setThemes(resp.themes.filter(th => !th.preset))
          const selected = resp.themes.find(th => th.active)
          setActive(selected?.preset || selected?.id || 'dawn')
          setUpdate(resp.update)
        }
      })
      .catch((e: any) => {
        if (live) {
          // Non-superusers without ManageSite land here; superuser-only
          // update section is hidden when the whole page is forbidden.
          if (e && e.status === 403) setIsSuperuser(false)
          setError(t('console.themes.load_failed'))
        }
      })
      .finally(() => {
        if (live) setLoading(false)
      })
    return () => {
      live = false
    }
  }, [])

  // The update section is superuser-only; probe it once via check_update.
  // A 403 there simply hides the section instead of failing the page.
  useEffect(() => {
    let live = true
    checkUpdate()
      .then(resp => {
        if (live) {
          setIsSuperuser(true)
          setUpdate(prev => (prev ? { ...prev, latest_version: resp.latest_version, has_update: resp.has_update } : prev))
        }
      })
      .catch(() => {
        if (live) setIsSuperuser(false)
      })
    return () => {
      live = false
    }
  }, [])

  const onActivate = useConstCallback(async (id: number | string) => {
    if (activating !== null) return
    setActivating(id)
    setError(null)
    setNotice(null)
    try {
      await activateTheme(id)
      setActive(id)
      setNotice(t('console.themes.activated'))
    } catch {
      setError(t('console.themes.activate_failed'))
    } finally {
      setActivating(null)
    }
  })

  const onCheck = useConstCallback(async () => {
    if (checking) return
    setChecking(true)
    setError(null)
    setNotice(null)
    try {
      const resp = await checkUpdate()
      setUpdate(prev => (prev ? { ...prev, latest_version: resp.latest_version, has_update: resp.has_update } : prev))
      setNotice(resp.has_update ? t('console.themes.update_available', { version: resp.latest_version }) : t('console.themes.update_newest'))
    } catch {
      setError(t('console.themes.check_failed'))
    } finally {
      setChecking(false)
    }
  })

  if (loading) return <Styled.Loading>{t('console.themes.loading')}</Styled.Loading>

  return (
    <div>
      <Styled.H1>{t('console.themes.title')}</Styled.H1>
      <Styled.Desc>{t('console.themes.desc')}</Styled.Desc>
      {error && (
        <Styled.Notice role="alert" $kind="error">
          {error}
        </Styled.Notice>
      )}
      {notice && (
        <Styled.Notice role="status" $kind="ok">
          {notice} ·{' '}
          <a href="/" target="_blank" rel="noopener noreferrer">
            {t('console.themes.home')}
          </a>
        </Styled.Notice>
      )}
      {update && (
        <>
          <h2>{t('console.themes.browse')}</h2>
          <Styled.Desc>{t('console.themes.preset_hint')}</Styled.Desc>
          <ThemeGallery active={active} pending={activating} onActivate={onActivate} />
          <h2>{t('console.themes.custom')}</h2>
          <Styled.Desc>{t(themes.length ? 'console.themes.css_hint' : 'console.themes.empty_custom')}</Styled.Desc>
          <Styled.Field>
            <Styled.Button as="a" href="/-/admin/themes/new" style={{ display: 'inline-block' }}>
              {t('console.themes.new')}
            </Styled.Button>
          </Styled.Field>
          {themes.length > 0 && (
            <Styled.CardGrid>
              {themes.map(th => (
                <Styled.Card key={th.id} style={{ overflowWrap: 'anywhere' }}>
                  <strong>{th.name}</strong>
                  <Styled.CardLabel>
                    <code>{th.slug}</code>
                  </Styled.CardLabel>
                  <div style={{ display: 'flex', alignItems: 'center', gap: '12px', flexWrap: 'wrap', marginTop: '12px' }}>
                    <a href={'/-/admin/themes/' + th.id}>{t('console.themes.edit')}</a>
                    {active === th.id ? (
                      <strong>{t('console.themes.active')}</strong>
                    ) : (
                      <Styled.Button onClick={() => onActivate(th.id)} disabled={activating !== null}>
                        {activating === th.id ? t('console.themes.activating') : t('console.themes.activate')}
                      </Styled.Button>
                    )}
                  </div>
                </Styled.Card>
              ))}
            </Styled.CardGrid>
          )}
        </>
      )}

      {isSuperuser && update && (
        <div style={{ marginTop: '1.5rem' }}>
          <Styled.H1 style={{ fontSize: '1.05rem', marginBottom: 4 }}>{t('console.themes.update_title')}</Styled.H1>
          <Styled.Desc style={{ marginBottom: 10, fontSize: 13 }}>{t('console.themes.update_desc')}</Styled.Desc>
          <UpdateStrip>
            <span className="ver">
              <span className="k">{t('console.themes.current_version')}</span>
              <code className="v">{update.current_version || '—'}</code>
            </span>
            <span className="ver">
              <span className="k">{t('console.themes.latest_version')}</span>
              <code className="v">{update.latest_version || t('console.themes.unknown')}</code>
            </span>
            <span className="act">
              <Styled.Button onClick={onCheck} disabled={checking}>
                {checking ? t('console.themes.checking') : t('console.themes.check_update')}
              </Styled.Button>
              {update.has_update && (
                <Styled.Button as="a" href="/-/admin/update" style={{ textDecoration: 'none', display: 'inline-block' }}>
                  {t('console.themes.go_update')}
                </Styled.Button>
              )}
            </span>
          </UpdateStrip>
          {update.has_update && (
            <Styled.Notice $kind="error">{t('console.themes.update_available', { version: update.latest_version })}</Styled.Notice>
          )}
        </div>
      )}
    </div>
  )
}

export default ConsoleThemes

/* Versions and the check button share one low strip instead of two big cards. */
const UpdateStrip = styled.div`
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 8px 24px;
  padding: 10px 14px;
  border: 1px solid var(--line);
  border-radius: 12px;
  background: var(--panel, transparent);
  .ver { display: inline-flex; align-items: baseline; gap: 8px; min-width: 0; }
  .k { font-size: 13px; color: var(--muted); white-space: nowrap; }
  .v {
    font: 600 15px/1.3 ui-monospace, SFMono-Regular, Menlo, Consolas, monospace;
    color: var(--ink); background: none; padding: 0; overflow-wrap: anywhere;
  }
  .act { margin-left: auto; display: inline-flex; gap: 8px; }
  @media (max-width: 520px) { .act { margin-left: 0; } }
`
