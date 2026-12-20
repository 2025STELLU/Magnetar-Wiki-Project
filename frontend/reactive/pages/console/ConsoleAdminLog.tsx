import * as React from 'react'
import { useEffect, useState } from 'react'
import { AdminLogAction, AdminLogEntry, listAdminLog, LogModule } from '~api/console-adminlog'
import useConstCallback from '~util/const-callback'
import { t } from '~util/i18n'
import * as Styled from './Console.styles'

const PAGE_SIZE = 50
const ACTIONS: AdminLogAction[] = ['', 'create', 'change', 'delete']

function actionLabel(action: string): string {
  if (action === 'create') return t('console.adminlog.action_create')
  if (action === 'change') return t('console.adminlog.action_change')
  if (action === 'delete') return t('console.adminlog.action_delete')
  return action || '—'
}

function formatTime(iso: string): string {
  const d = new Date(iso)
  return isNaN(d.getTime()) ? iso : d.toLocaleString()
}

const ConsoleAdminLog: React.FC = () => {
  const [actorInput, setActorInput] = useState('')
  const [actor, setActor] = useState('')
  const [screen, setScreen] = useState('')
  const [modules, setModules] = useState<LogModule[]>([])
  const [action, setAction] = useState<AdminLogAction>('')
  const [entries, setEntries] = useState<AdminLogEntry[]>([])
  const [total, setTotal] = useState(0)
  const [offset, setOffset] = useState(0)
  const [loading, setLoading] = useState(false)
  const [notice, setNotice] = useState<{ kind: 'ok' | 'error'; text: string } | null>(null)

  const request = React.useRef(0)
  const loadList = useConstCallback((a: string, act: AdminLogAction, off: number, mod: string) => {
    const token = ++request.current
    setLoading(true)
    setNotice(null)
    listAdminLog(a, act, off, mod)
      .then(resp => {
        if (token !== request.current) return
        setEntries(resp.entries)
        setModules(resp.screens ?? [])
        setTotal(resp.total)
      })
      .catch(() => {
        if (token !== request.current) return
        setEntries([])
        setNotice({ kind: 'error', text: t('console.adminlog.load_failed') })
      })
      .finally(() => {
        if (token === request.current) setLoading(false)
      })
  })

  useEffect(() => {
    loadList('', '', 0, '')
  }, [loadList])

  const onSearch = useConstCallback(() => {
    const a = actorInput.trim()
    setActor(a)
    setOffset(0)
    loadList(a, action, 0, screen)
  })

  const onActionChange = useConstCallback((act: AdminLogAction) => {
    setAction(act)
    setOffset(0)
    loadList(actor, act, 0, screen)
  })

  const goPage = useConstCallback((next: number) => {
    setOffset(next)
    loadList(actor, action, next, screen)
  })

  return (
    <>
      <Styled.H1>{t('console.adminlog.title')}</Styled.H1>
      <Styled.Desc>{t('console.adminlog.desc')}</Styled.Desc>
      {notice && <Styled.Notice $kind={notice.kind === 'ok' ? 'ok' : undefined}>{notice.text}</Styled.Notice>}

      <div style={{ display: 'flex', gap: 12, alignItems: 'flex-end', margin: '12px 0', flexWrap: 'wrap' }}>
        <Styled.Field style={{ margin: 0 }}>
          <Styled.Label htmlFor="log-actor">{t('console.adminlog.actor_filter')}</Styled.Label>
          <Styled.Input
            id="log-actor"
            value={actorInput}
            placeholder={t('console.adminlog.actor_placeholder')}
            onChange={e => setActorInput(e.target.value)}
            onKeyDown={e => {
              if (e.key === 'Enter') onSearch()
            }}
            style={{ width: 200 }}
          />
        </Styled.Field>
        <Styled.Field style={{ margin: 0 }}>
          <Styled.Label htmlFor="log-action">{t('console.adminlog.action_filter')}</Styled.Label>
          <select
            id="log-action"
            value={action}
            onChange={e => onActionChange(e.target.value as AdminLogAction)}
            style={{ padding: '8px', fontSize: 14, border: '1px solid #ccc', borderRadius: 4 }}
          >
            {ACTIONS.map(a => (
              <option key={a} value={a}>
                {a === '' ? t('console.adminlog.action_all') : actionLabel(a)}
              </option>
            ))}
          </select>
        </Styled.Field>
        <Styled.Field style={{ margin: 0 }}>
          <Styled.Label htmlFor="log-module">{t('console.adminlog.module')}</Styled.Label>
          <select
            id="log-module"
            value={screen}
            onChange={e => {
              const next = e.target.value
              setScreen(next)
              setOffset(0)
              loadList(actor, action, 0, next)
            }}
            style={{ padding: '8px', fontSize: 14, border: '1px solid #ccc', borderRadius: 4 }}
          >
            <option value="">{t('console.adminlog.module_all')}</option>
            {modules.map(m => <option key={m.screen} value={m.screen}>{m.label}</option>)}
          </select>
        </Styled.Field>
        <Styled.Button onClick={onSearch}>{t('console.adminlog.search')}</Styled.Button>
      </div>

      {loading ? (
        <Styled.Loading>{t('console.adminlog.loading')}</Styled.Loading>
      ) : entries.length === 0 ? (
        <Styled.Desc>{t('console.adminlog.no_entries')}</Styled.Desc>
      ) : (
        <>
          <Styled.Table>
            <thead>
              <tr>
                <th>{t('console.adminlog.time_col')}</th>
                <th>{t('console.adminlog.actor_col')}</th>
                <th>{t('console.adminlog.action_col')}</th>
                <th>{t('console.adminlog.module')}</th>
                <th>{t('console.adminlog.target_col')}</th>
                <th>{t('console.adminlog.detail_col')}</th>
              </tr>
            </thead>
            <tbody>
              {entries.map(e => (
                <tr key={e.id}>
                  <td style={{ whiteSpace: 'nowrap' }}>{formatTime(e.created_at)}</td>
                  <td>{e.actor || '—'}</td>
                  <td>{actionLabel(e.action)}</td>
                  <td>{e.screen_label || e.screen || '—'}</td>
                  <td style={{ maxWidth: 220 }}>{e.target || '—'}</td>
                  <td style={{ maxWidth: 360 }}>
                    {e.detail && e.detail.length > 80 ? (
                      <details>
                        <summary style={{ cursor: 'pointer', color: 'var(--accent)' }}>{t('console.shell.event')}</summary>
                        <div style={{ whiteSpace: 'pre-wrap' }}>{e.detail}</div>
                      </details>
                    ) : (
                      e.detail || '—'
                    )}
                  </td>
                </tr>
              ))}
            </tbody>
          </Styled.Table>
          <div style={{ display: 'flex', gap: 12, alignItems: 'center', marginTop: 12 }}>
            <Styled.Button onClick={() => goPage(offset - PAGE_SIZE)} disabled={offset === 0}>
              {t('console.adminlog.prev_page')}
            </Styled.Button>
            <span style={{ fontSize: 14, color: '#666' }}>
              {t('console.adminlog.page_info', { from: total === 0 ? 0 : offset + 1, to: Math.min(offset + PAGE_SIZE, total), total })}
            </span>
            <Styled.Button onClick={() => goPage(offset + PAGE_SIZE)} disabled={offset + PAGE_SIZE >= total}>
              {t('console.adminlog.next_page')}
            </Styled.Button>
          </div>
        </>
      )}
    </>
  )
}

export default ConsoleAdminLog
