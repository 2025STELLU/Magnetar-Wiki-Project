import * as React from 'react'
import { useEffect, useState } from 'react'
import { ConsoleOverview, getConsoleOverview } from '~api/console'
import { t } from '~util/i18n'
import ConsoleMagnetar from './ConsoleMagnetar'
import * as Styled from './Console.styles'

const statsLinks = [
  ['articles', 'pages', 'file-alt'],
  ['users', 'users', 'users'],
  ['pending_reports', 'reports', 'flag'],
  ['pending_tickets', 'tickets', 'inbox'],
] as const

const shortcuts = [
  ['site', 'site', 'sliders-h', 'settings'],
  ['themes', 'themes', 'palette', 'appearance'],
  ['roles', 'roles', 'user-shield', 'roles'],
  ['adminlog', 'admin-log', 'history', 'history'],
]

const ConsoleDashboard: React.FC = () => {
  const [stats, setStats] = useState<ConsoleOverview | null>(null)
  const [updated, setUpdated] = useState('')
  const [failed, setFailed] = useState(false)
  const [loading, setLoading] = useState(true)
  const [revision, setRevision] = useState(0)

  useEffect(() => {
    let live = true
    setLoading(true)
    setFailed(false)
    getConsoleOverview()
      .then(resp => {
        if (!live) return
        setStats(resp)
        setUpdated(new Date().toLocaleTimeString())
      })
      .catch(() => {
        if (!live) return
        setStats(null)
        setFailed(true)
      })
      .finally(() => {
        if (live) setLoading(false)
      })
    return () => {
      live = false
    }
  }, [revision])

  return (
    <>
      <Styled.Overview>
        <Styled.H1>{t('console.overview.title')}</Styled.H1>
        <Styled.Desc>{t('console.overview.desc')}</Styled.Desc>
        <ConsoleMagnetar />
      </Styled.Overview>
      <Styled.Bar>
        <span role="status">{loading ? t('console.overview.loading') : stats ? t('console.shell.updated', { time: updated }) : ''}</span>
        <Styled.Button disabled={loading} onClick={() => setRevision(v => v + 1)}>
          <i className="fas fa-sync-alt" aria-hidden="true" />
          {t(failed ? 'console.shell.retry' : 'console.shell.refresh')}
        </Styled.Button>
      </Styled.Bar>
      {failed && <Styled.Notice>{t('console.shell.failed')}</Styled.Notice>}
      {stats && (
        <>
          <Styled.CardGrid aria-busy={loading}>
            {statsLinks.map(([key, path, icon]) => (
              <Styled.Stat key={key} data-console-stat={key} to={'/console/' + path} $pending={key.startsWith('pending') && stats[key] > 0}>
                <i aria-hidden="true" className={'fas fa-' + icon} />
                <i aria-hidden="true" className="fas fa-arrow-right" />
                <Styled.CardLabel>{t('console.overview.' + key)}</Styled.CardLabel>
                <Styled.CardValue>{stats[key].toLocaleString()}</Styled.CardValue>
              </Styled.Stat>
            ))}
          </Styled.CardGrid>
          <Styled.H1 as="h2" style={{ margin: '32px 0 14px', fontSize: 18 }}>
            {t('console.shell.shortcuts')}
          </Styled.H1>
          <Styled.Links>
            {shortcuts.map(([name, path, icon, hint]) => (
              <Styled.Shortcut key={name} to={'/console/' + path}>
                <i aria-hidden="true" className={'fas fa-' + icon} />
                <span>
                  <strong>{t('console.nav.' + name)}</strong>
                  <small>{t('console.shell.' + hint)}</small>
                </span>
              </Styled.Shortcut>
            ))}
          </Styled.Links>
        </>
      )}
    </>
  )
}

export default ConsoleDashboard
