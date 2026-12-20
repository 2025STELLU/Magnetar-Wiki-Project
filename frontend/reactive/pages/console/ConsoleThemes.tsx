import * as React from 'react'
import { useEffect, useState } from 'react'
import { activateTheme, getThemes, ThemeInfo, ThemesResponse } from '~api/console-themes'
import useConstCallback from '~util/const-callback'
import { t } from '~util/i18n'
import { Link, useLocation } from 'react-router-dom'
import ConsoleThemeEditor from './ConsoleThemeEditor'
import { useConfigContext } from '~reactive/config'
import * as Styled from './Console.styles'
import ThemeGallery from './ThemeGallery'

const ConsoleThemes: React.FC = () => {
  const query = new URLSearchParams(useLocation().search)
  const edit = query.get('edit')
  return edit
    ? <ConsoleThemeEditor key={query.toString()} edit={edit} preset={query.get('preset')} />
    : <ConsoleThemeList />
}

const ConsoleThemeList: React.FC = () => {
  const [themes, setThemes] = useState<ThemeInfo[]>([])
  const [update, setUpdate] = useState<ThemesResponse['update'] | null>(null)
  const { user } = useConfigContext()
  const [loading, setLoading] = useState(true)
  const [active, setActive] = useState<string | number>('dawn')
  const [activating, setActivating] = useState<number | string | null>(null)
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
      .catch(() => {
        if (live) {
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
            <Styled.Button as={Link} to="/console/themes?edit=new" style={{ display: 'inline-block' }}>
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
                    <Link to={'/console/themes?edit=' + th.id}>{t('console.themes.edit')}</Link>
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

      {user.admin && (
        <div style={{ marginBlockStart: 'clamp(1rem, 2vw, 1.5rem)' }}>
          <Styled.Button as="a" href="/-/console/updates">
            {t('console.nav.updates')}
          </Styled.Button>
        </div>
      )}
    </div>
  )
}

export default ConsoleThemes
