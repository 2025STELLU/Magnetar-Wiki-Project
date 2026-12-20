import * as React from 'react'
import { getReportConversation, type ReportConversationMessage } from '~api/console-reports'
import { APIError } from '~util/fetch-util'
import { t } from '~util/i18n'
import * as Styled from './Console.styles'

const label = (key: string) => t('console.reports.conversation.' + key)

export default function ConsoleReportConversation({ id }: { id: number }) {
  const region = React.useId()
  const request = React.useRef<AbortController | null>(null)
  const [open, setOpen] = React.useState(false)
  const [loading, setLoading] = React.useState(false)
  const [error, setError] = React.useState('')
  const [messages, setMessages] = React.useState<ReportConversationMessage[]>([])

  React.useEffect(() => () => request.current?.abort(), [])

  function close() {
    request.current?.abort()
    request.current = null
    setOpen(false)
    setMessages([])
    setError('')
    setLoading(false)
  }

  async function load() {
    request.current?.abort()
    const controller = new AbortController()
    request.current = controller
    setOpen(true)
    setLoading(true)
    setMessages([])
    setError('')
    try {
      const response = await getReportConversation(id, controller.signal)
      if (!controller.signal.aborted) setMessages(response.messages)
    } catch (err) {
      if (!controller.signal.aborted) setError(label(err instanceof APIError && err.status === 410 ? 'gone' : 'failed'))
    } finally {
      if (!controller.signal.aborted) setLoading(false)
    }
  }

  return <Styled.Field>
    <Styled.Button type="button" aria-expanded={open} aria-controls={region} onClick={open ? close : load}>
      {label(open ? 'hide' : 'show')}
    </Styled.Button>
    <div id={region} hidden={!open}>
      <Styled.Desc>{label('private')}</Styled.Desc>
      {loading ? <div role="status">{t('console.reports.loading')}</div> :
        error ? <div role="alert">{error} <Styled.RowButton type="button" onClick={load}>{label('retry')}</Styled.RowButton></div> :
        messages.length ? <ul>
          {messages.map(message => <li key={message.id}>
            <strong>{message.sender_name}</strong>{' '}
            <time dateTime={message.created_at}>{new Date(message.created_at).toLocaleString()}</time>
            <div style={{ whiteSpace: 'pre-wrap', overflowWrap: 'anywhere' }}>{message.body}</div>
          </li>)}
        </ul> : <Styled.Desc>{label('empty')}</Styled.Desc>}
    </div>
  </Styled.Field>
}
