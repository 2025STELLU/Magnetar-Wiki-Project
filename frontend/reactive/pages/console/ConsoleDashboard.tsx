import * as React from 'react'
import { useEffect, useState } from 'react'
import styled from 'styled-components'
import { ConsoleMailStatus, ConsoleOverview, getConsoleOverview } from '~api/console'
import { t } from '~util/i18n'
import * as Styled from './Console.styles'
import ConsoleMagnetar from './ConsoleMagnetar'
import ConsoleOverviewDetails from './ConsoleOverviewDetails'
import ConsoleWorkbench from './ConsoleWorkbench'

const statsLinks = [
  ['articles', 'pages', 'file-alt'],
  ['users', 'users', 'users'],
  ['pending_reports', 'reports', 'flag'],
  ['pending_tickets', 'tickets', 'inbox', '?type=ticket'],
  ['pending_applications', 'tickets', 'user-check', '?type=application'],
  ['open_invites', 'invites', 'link', '?status=unused'],
] as const

const MailPanel = styled.section`
  margin-top: 12px;
  padding: 12px 16px;
  border: 1px solid var(--line);
  border-radius: 10px;
  color: var(--ink);
  background: var(--wash);
  h2 {
    margin: 0 0 5px;
    font-size: 15px;
  }
  h2 i {
    margin-inline-end: 8px;
  }
  p {
    margin: 4px 0 0;
    color: var(--muted);
  }
`

function ConsoleMailSummary({ status }: { status?: ConsoleMailStatus }) {
  if (status !== 'tls-configured' && status !== 'disabled' && status !== 'invalid') return null
  return (
    <MailPanel aria-labelledby="console-mail-title" data-console-mail-status={status}>
      <h2 id="console-mail-title">
        <i className="fas fa-envelope" aria-hidden="true" />
        {t('console.mail.title')}
      </h2>
      <strong>{t('console.mail.' + status)}</strong>
      <p>{t('console.mail.' + status + '.detail')}</p>
    </MailPanel>
  )
}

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
            {statsLinks
              .filter(([key, path]) => stats.tools.includes(path) && stats[key] != null)
              .map(([key, path, icon, filter]) => (
                <Styled.Stat key={key} data-console-stat={key} to={'/console/' + path + (filter ?? '')} $pending={(key.startsWith('pending') || key === 'open_invites') && (stats[key] ?? 0) > 0}>
                  <i aria-hidden="true" className={'fas fa-' + icon} />
                  <i aria-hidden="true" className="fas fa-arrow-right" />
                  <Styled.CardLabel>{t('console.overview.' + key)}</Styled.CardLabel>
                  <Styled.CardValue>{stats[key]?.toLocaleString()}</Styled.CardValue>
                </Styled.Stat>
              ))}
          </Styled.CardGrid>
          <ConsoleMailSummary status={stats.mail_status} />
          <ConsoleOverviewDetails stats={stats} />
          <ConsoleWorkbench stats={stats} />
        </>
      )}
    </>
  )
}

export default ConsoleDashboard
