import * as React from 'react'
import { Link } from 'react-router-dom'
import { applyUpdateAction, ConsoleUpdatePanel, readUpdatePanel, UpdateDecision } from '~api/console-updates'
import { t } from '~util/i18n'
import * as Styled from './Console.styles'

const label = (name: string) => t('console.updates.' + name)
const decisions: UpdateDecision[] = ['postpone', 'skip', 'now']

function Notes({ value }: { value: string }) {
  let url: URL | undefined
  try { url = new URL(value) } catch { /* A release may carry plain text, not a URL. */ }
  if (url && (url.protocol === 'https:' || url.protocol === 'http:')) {
    return <div><a href={url.href} target="_blank" rel="noopener noreferrer">{label('notes')}</a></div>
  }
  return <details><summary>{label('notes')}</summary><div style={{ whiteSpace: 'pre-wrap', overflowWrap: 'anywhere' }}>{value}</div></details>
}

// Reading update notices must never request a release check or start an update.
function useStatus() {
  const [data, setData] = React.useState<ConsoleUpdatePanel | null>(null)
  const [error, setError] = React.useState(false)
  const [revision, reload] = React.useReducer((n: number) => n + 1, 0)
  React.useEffect(() => {
    let live = true
    setError(false)
    setData(null)
    readUpdatePanel().then(v => { if (live) setData(v) }, () => { if (live) setError(true) })
    return () => { live = false }
  }, [revision])
  return { data, setData, error, reload }
}

export function ConsoleUpdateSummary() {
  const { data } = useStatus()
  if (!data?.messages.length) return null
  return (
    <Styled.Notice $kind={data.messages.some(m => m.warning) ? 'error' : 'ok'}>
      {data.messages.map((m, i) => (
        <div key={i} style={{ overflowWrap: 'anywhere' }}>
          {m.text}{m.detail && <div>{m.detail}</div>}
          {m.notes && <Notes value={m.notes} />}
        </div>
      ))}
      <Link to="/console/updates">{label('open')}</Link>
    </Styled.Notice>
  )
}

export default function ConsoleUpdates() {
  const { data, setData, error, reload } = useStatus()
  const [busy, setBusy] = React.useState(false)
  const inFlight = React.useRef(false)
  const [feedback, setFeedback] = React.useState('')
  const [failed, setFailed] = React.useState(false)
  async function run(action: UpdateDecision | 'check') {
    if (!data || inFlight.current) return
    const version = action === 'check' ? undefined : data.targets[action]
    if (action !== 'check' && (!version || !window.confirm(t('console.updates.confirm', { action: label(action), version })))) return
    inFlight.current = true
    setBusy(true)
    setFeedback('')
    try {
      const next = await applyUpdateAction(action, version)
      setData(next)
      const checkError = action === 'check' && next.check_error
      setFailed(!!checkError)
      setFeedback(checkError ? t('console.themes.check_failed') + ': ' + checkError : label(action === 'check' ? 'checked' : 'saved'))
    } catch (e) {
      setFailed(true)
      setFeedback((e as { status?: number }).status === 409 ? label('stale') : label('error'))
      reload()
    } finally {
      inFlight.current = false
      setBusy(false)
    }
  }
  return (
    <>
      <Styled.H1>{t('console.nav.updates')}</Styled.H1>
      {feedback && <Styled.Notice $kind={failed ? 'error' : 'ok'}>{feedback}</Styled.Notice>}
      {error ? <Styled.Notice $kind="error">{label('error')} <Styled.RowButton onClick={reload}>{label('reload')}</Styled.RowButton></Styled.Notice> :
        !data ? <Styled.Loading>{t('console.themes.loading')}</Styled.Loading> : <>
          <Styled.Desc>{t('console.themes.current_version')}: <code>{data.current || '—'}</code> · {t('console.themes.latest_version')}: <code>{data.latest || t('console.themes.unknown')}</code></Styled.Desc>
          {data.messages.map((m, i) => (
            <Styled.Notice key={i} $kind={m.warning ? 'error' : 'ok'}>
              <strong>{m.text}</strong>
              {m.detail && <div style={{ overflowWrap: 'anywhere' }}>{m.detail}</div>}
              {m.notes && <Notes value={m.notes} />}
            </Styled.Notice>
          ))}
          <div style={{ display: 'flex', gap: 8, flexWrap: 'wrap' }}>
            <Styled.Button disabled={busy} onClick={() => run('check')}>{t('console.themes.check_update')}</Styled.Button>
            {decisions.filter(action => !!data.targets[action]).map(action =>
              <Styled.Button key={action} disabled={busy} onClick={() => run(action)}>{label(action)}</Styled.Button>
            )}
          </div>
        </>}
    </>
  )
}
