import * as React from 'react'
import { useEffect, useLayoutEffect, useRef, useState } from 'react'
import { applyPageBatch, ConsolePage, PageBatchAction, PageBatchState } from '~api/console-pages'
import { t } from '~util/i18n'
import * as Styled from './Console.styles'

const label = (key: string, vars?: Record<string, string | number>) => t('console.page_batch.' + key, vars)
const actions: PageBatchAction[] = ['index', 'noindex', 'revert', 'delete']

interface Props {
  pages: ConsolePage[]
  disabled: boolean
  onBusy: (busy: boolean) => void
  onDone: (removed: number) => void
}

interface Plan {
  action: PageBatchAction
  pages: ConsolePage[]
  steps: number
}

export default function ConsolePageBatch({ pages, disabled, onBusy, onDone }: Props) {
  const [action, setAction] = useState<PageBatchAction>('noindex')
  const [steps, setSteps] = useState('1')
  const [plan, setPlan] = useState<Plan>()
  const [busy, setBusy] = useState(false)
  const [failed, setFailed] = useState(false)
  const [results, setResults] = useState<{ name: string; state: PageBatchState }[]>()
  const running = useRef(false)
  const mounted = useRef(false)
  const dialog = useRef<HTMLDialogElement>(null)
  const cancel = useRef<HTMLButtonElement>(null)
  const opener = useRef<HTMLButtonElement>(null)

  useEffect(() => {
    mounted.current = true
    return () => { mounted.current = false }
  }, [])
  useLayoutEffect(() => {
    if (plan) {
      dialog.current?.showModal()
      cancel.current?.focus()
    }
  }, [plan])

  function close() {
    dialog.current?.close()
    setPlan(undefined)
    opener.current?.focus()
  }

  async function apply() {
    if (!plan || disabled || running.current) return
    running.current = true
    setBusy(true)
    onBusy(true)
    try {
      const { results } = await applyPageBatch(plan.action, plan.pages, plan.steps)
      if (!mounted.current) return
      const byID = new Map(results.map(r => [r.id, r.state]))
      const outcomes = plan.pages.map(p => ({ name: p.name, state: byID.get(p.id) || ('failed' as const) }))
      setResults(outcomes)
      close()
      onDone(plan.action === 'delete' ? outcomes.filter(p => p.state === 'ok').length : 0)
    } catch {
      if (!mounted.current) return
      setFailed(true)
      close()
      onDone(0)
    } finally {
      running.current = false
      if (mounted.current) {
        setBusy(false)
        onBusy(false)
      }
    }
  }

  const depth = action === 'revert' ? Number(steps) : 0
  const invalid = action === 'revert' && (!Number.isInteger(depth) || depth < 1 || depth > 50)

  return (
    <section aria-label={label('title')}>
      <div style={{ display: 'flex', flexWrap: 'wrap', gap: 8, alignItems: 'center', margin: '12px 0' }}>
        <span role="status">{label('selected', { count: pages.length })}</span>
        <select aria-label={label('action')} value={action} disabled={disabled || busy} onChange={e => setAction(e.target.value as PageBatchAction)}>
          {actions.map(value => <option key={value} value={value}>{label(value)}</option>)}
        </select>
        {action === 'revert' && <input aria-label={label('steps')} type="number" min={1} max={50}
          style={{ width: 80 }} value={steps} disabled={disabled || busy} onChange={e => setSteps(e.target.value)} />}
        <Styled.Button type="button" ref={opener} disabled={disabled || busy || pages.length === 0 || invalid}
          onClick={() => { setFailed(false); setResults(undefined); setPlan({ action, pages, steps: depth }) }}>
          {label('review')}
        </Styled.Button>
      </div>
      {failed && <p role="alert">{label('failed_request')}</p>}
      {results && <details open>
        <summary>{label('outcomes', { count: results.filter(r => r.state === 'ok').length, total: results.length })}</summary>
        <ul>{results.map(r => <li key={r.name}>{r.name} · {label(r.state)}</li>)}</ul>
      </details>}

      {plan && <Styled.PermissionLeave ref={dialog} aria-labelledby="page-batch-plan" onCancel={e => {
        e.preventDefault()
        if (!running.current) close()
      }}>
        <h2 id="page-batch-plan">{label(plan.action)} · {label('selected', { count: plan.pages.length })}</h2>
        <p>{label(plan.action + '_hint', { steps: plan.steps })}</p>
        <ul style={{ maxHeight: '40vh', overflowY: 'auto' }}>{plan.pages.map(p => <li key={p.id}>{p.name}</li>)}</ul>
        <footer>
          <button type="button" ref={cancel} disabled={busy} onClick={close}>{t('console.pages.delete_cancel')}</button>
          <Styled.Button type="button" disabled={busy} data-discard="" onClick={apply}>{label(busy ? 'applying' : 'apply')}</Styled.Button>
        </footer>
      </Styled.PermissionLeave>}
    </section>
  )
}
