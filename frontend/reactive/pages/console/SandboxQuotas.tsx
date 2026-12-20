import * as React from 'react'
import styled from 'styled-components'
import { getSandboxQuotas, saveSandboxQuotas } from '~api/console-subsites'
import { APIError } from '~util/fetch-util'
import { t } from '~util/i18n'
import * as C from './Console.styles'
import * as S from './Subsites.styles'

const label = (key: string, args?: Record<string, string | number>) => t('console.sandbox.' + key, args)

const Grid = styled.div`
  display: grid;
  grid-template-columns: repeat(auto-fill, minmax(5.5rem, 1fr));
  gap: 8px;
  margin: 10px 0 12px;
  label {
    display: grid;
    gap: 4px;
    font-size: 0.82rem;
  }
`

// Page caps per account level for the sandbox site. Lowering a cap never
// removes pages; it only stops new ones.
export default function SandboxQuotas() {
  const [pages, setPages] = React.useState<number[] | null>(null)
  const [domain, setDomain] = React.useState('')
  const [notice, setNotice] = React.useState<{ kind: 'ok' | 'error'; text: string } | null>(null)
  const [busy, setBusy] = React.useState(false)

  React.useEffect(() => {
    const ctl = new AbortController()
    getSandboxQuotas(ctl.signal).then(
      d => {
        setPages(d.pages)
        setDomain(d.domain)
      },
      e => !ctl.signal.aborted && setNotice({ kind: 'error', text: e instanceof APIError ? e.message : String(e) }),
    )
    return () => ctl.abort()
  }, [])

  if (!pages) return notice ? <C.Notice>{notice.text}</C.Notice> : null

  const save = async () => {
    setBusy(true)
    setNotice(null)
    try {
      const d = await saveSandboxQuotas(pages)
      setPages(d.pages)
      setNotice({ kind: 'ok', text: label('saved') })
    } catch (e) {
      setNotice({ kind: 'error', text: e instanceof APIError ? e.message : String(e) })
    } finally {
      setBusy(false)
    }
  }

  return (
    <S.Section aria-labelledby="sandbox-quotas">
      <h2 id="sandbox-quotas" tabIndex={-1}>
        <i className="fas fa-flask" aria-hidden="true" /> {label('title')}
      </h2>
      <p>{label('hint', { domain: domain || 'sandbox' })}</p>
      <Grid>
        {pages.map((n, i) => (
          <label key={i}>
            Lv{i + 1}
            <C.Input
              type="number"
              min={0}
              max={10000}
              value={n}
              disabled={busy}
              onChange={e => {
                const v = Math.max(0, Math.min(10000, Math.floor(Number(e.target.value) || 0)))
                setPages(p => p && p.map((x, j) => (j === i ? v : x)))
              }}
            />
          </label>
        ))}
      </Grid>
      {notice && <C.Notice $kind={notice.kind}>{notice.text}</C.Notice>}
      <C.Button type="button" onClick={save} disabled={busy}>
        {label(busy ? 'saving' : 'save')}
      </C.Button>
    </S.Section>
  )
}
