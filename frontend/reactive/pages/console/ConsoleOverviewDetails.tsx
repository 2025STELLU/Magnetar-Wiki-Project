import * as React from 'react'
import { Link } from 'react-router-dom'
import type { ConsoleOverview } from '~api/console'
import { t } from '~util/i18n'
import * as Styled from './Console.styles'

const label = (key: string) => t('console.overview.detail.' + key)
const timestamp = (iso: string) => <time dateTime={iso}>{new Date(iso).toLocaleString()}</time>

export default function ConsoleOverviewDetails({ stats }: { stats: ConsoleOverview }) {
  const { site_summary: site, recent_actions: actions, recent_changes: changes } = stats
  return <>
    {site && <section aria-labelledby="overview-site">
      <h2 id="overview-site">{label('site')}</h2>
      <strong>{site.title}</strong>
      <p>{site.home_page}{site.language && ' · ' + site.language}{site.time_zone && ' · ' + site.time_zone}</p>
      <Link to="/console/site">{t('console.nav.site')}</Link>
    </section>}
    {changes && <section aria-labelledby="overview-revisions">
      <h2 id="overview-revisions">{label('revisions')}</h2>
      {changes.length ? <Styled.Table><thead><tr>
        <th>{label('page')}</th><th>{label('author')}</th><th>{label('changes')}</th><th>{label('time')}</th>
      </tr></thead><tbody>
        {changes.map((c, i) => <tr key={c.page + ':' + c.revision + ':' + i}>
          <td><a href={c.page}>{c.title}</a> <small>#{c.revision}</small></td>
          <td>{c.profile ? <a href={c.profile}>{c.author}</a> : c.author || '—'}</td>
          <td>{c.flags.map((flag, index) => <small key={index} title={flag.label}>{flag.id}{' '}</small>)}{c.comment}</td>
          <td>{timestamp(c.at)}</td>
        </tr>)}
      </tbody></Styled.Table> : <Styled.Desc>{label('empty')}</Styled.Desc>}
      <a href="/system:recent-changes">{label('all_changes')}</a>
    </section>}
    {actions && <section aria-labelledby="overview-actions">
      <h2 id="overview-actions">{label('actions')}</h2>
      {actions.length ? <Styled.Table><thead><tr>
        <th>{t('console.adminlog.module')}</th><th>{t('console.adminlog.actor_col')}</th><th>{label('changes')}</th><th>{label('time')}</th>
      </tr></thead><tbody>
        {actions.map(a => <tr key={a.id}>
          <td>{a.screen_label || a.screen || '—'}</td>
          <td>{a.actor || '—'}</td>
          <td>{t('console.adminlog.action_' + a.action)} {a.detail || a.target}</td>
          <td>{timestamp(a.created_at)}</td>
        </tr>)}
      </tbody></Styled.Table> : <Styled.Desc>{label('empty')}</Styled.Desc>}
      <Link to="/console/admin-log">{t('console.adminlog.title')}</Link>
    </section>}
  </>
}
