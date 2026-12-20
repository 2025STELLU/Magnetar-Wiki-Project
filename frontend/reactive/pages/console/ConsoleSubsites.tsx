import * as React from 'react'
import { Availability, checkSubsite, createSubsite, getSubsites, Subsite, Subsites } from '~api/console-subsites'
import { APIError } from '~util/fetch-util'
import { t } from '~util/i18n'
import * as C from './Console.styles'
import SandboxQuotas from './SandboxQuotas'
import SubsiteRoles from './SubsiteRoles'
import * as S from './Subsites.styles'

const label = (key: string, args?: Record<string, string | number>) => t('console.subsites.' + key, args)

function Header({ domain }: { domain?: string }) {
  return (
    <S.Mast>
      <span>
        <i aria-hidden="true" className="fas fa-user-shield" /> {label('operator')}
        {domain && (
          <>
            {' '}
            · <bdi>{domain}</bdi>
          </>
        )}
      </span>
      <C.H1>{t('console.nav.subsites')}</C.H1>
      <p>{label('scope')}</p>
      <svg aria-hidden="true" viewBox="0 0 238 134" fill="none">
        <g stroke="#96dbff">
          <ellipse cx="122" cy="67" rx="113" ry="48" transform="rotate(-16 122 67)" opacity=".32" />
          <ellipse cx="122" cy="67" rx="103" ry="43" transform="rotate(20 122 67)" opacity=".24" />
          <path d="M29 83 122 67 193 14M122 67 195 110" strokeDasharray="4 4" opacity=".72" />
          <circle cx="122" cy="67" r="34" opacity=".25" />
          <circle cx="122" cy="67" r="44" opacity=".18" />
        </g>
        <g fill="#90f0ec" stroke="#254b95" strokeWidth="4">
          <circle cx="29" cy="83" r="7" />
          <circle cx="193" cy="14" r="7" />
          <circle cx="195" cy="110" r="7" />
        </g>
        <path fill="#e8fcff" d="M122 40Q125 64 149 67Q125 70 122 94Q119 70 95 67Q119 64 122 40" />
      </svg>
    </S.Mast>
  )
}

function siteLink(domain: string) {
  const local = (host: string) => host === 'localhost' || host.endsWith('.localhost')
  const port = local(location.hostname) && local(domain) && location.port ? ':' + location.port : ''
  return location.protocol + '//' + domain + port + '/'
}

function Addresses({ domain, media }: { domain: string; media: string }) {
  return (
    <S.Hosts id="subsite-hosts">
      <dt>
        <i aria-hidden="true" className="fas fa-globe" /> {label('pages')}
      </dt>
      <dd dir="ltr">{domain}</dd>
      <dt>
        <i aria-hidden="true" className="fas fa-photo-video" /> {label('media')}
      </dt>
      <dd dir="ltr">{media}</dd>
    </S.Hosts>
  )
}

interface CreateProps {
  base: string
  first: boolean
  busy: boolean
  setBusy: (busy: boolean) => void
  onCreated: (site: Subsite) => void
}

function Provision({ base, first, busy, setBusy, onCreated }: CreateProps) {
  const [slug, setSlug] = React.useState('')
  const [title, setTitle] = React.useState('')
  const [owner, setOwner] = React.useState('')
  const [check, setCheck] = React.useState<Availability>()
  const [failed, setFailed] = React.useState(false)
  const [revision, setRevision] = React.useState(0)
  const [error, setError] = React.useState('')
  const [creating, setCreating] = React.useState(false)
  const [created, setCreated] = React.useState<Subsite>()
  const valid = /^[a-z0-9](?:[a-z0-9-]{0,55}[a-z0-9])?$/.test(slug)
  const checked = check?.slug === slug ? check : undefined
  const titleTooLong = Array.from(title.trim()).length > 100
  const ready = checked?.available && !busy && !!title.trim() && !titleTooLong && !!owner.trim()

  React.useEffect(() => {
    if (!valid) return
    const controller = new AbortController()
    const timer = window.setTimeout(async () => {
      try {
        const result = await checkSubsite(slug, controller.signal)
        if (controller.signal.aborted) return
        if (result.slug !== slug || (result.available && (!result.domain || !result.media_domain || result.domain === result.media_domain))) {
          setFailed(true)
        } else {
          setCheck(result)
        }
      } catch {
        if (!controller.signal.aborted) setFailed(true)
      }
    }, 320)
    return () => {
      window.clearTimeout(timer)
      controller.abort()
    }
  }, [slug, valid, revision])

  function retry() {
    setCheck(undefined)
    setFailed(false)
    setRevision(v => v + 1)
  }

  async function submit(event: React.FormEvent) {
    event.preventDefault()
    if (!ready || !checked) return
    const input = { slug, title: title.trim(), owner: owner.trim() }
    if (!window.confirm(label('confirm_create', { ...input, host: checked.domain, media: checked.media_domain }))) return
    setBusy(true)
    setCreating(true)
    setError('')
    try {
      const site = await createSubsite(input)
      setCreated(site)
      setSlug('')
      setCheck(undefined)
      setTitle('')
      setOwner('')
      onCreated(site)
    } catch (err) {
      const reason = err instanceof APIError && err.fields?.reason
      if (reason && ['owner', 'title', 'invalid', 'reserved', 'taken'].includes(reason)) {
        setError(label(reason))
        if (reason !== 'owner' && reason !== 'title') retry()
      } else {
        setError(label(err instanceof APIError && [401, 403, 404].includes(err.status) ? 'denied' : 'uncertain'))
        retry()
      }
    } finally {
      setCreating(false)
      setBusy(false)
    }
  }

  function checkState() {
    if (!slug) return 'hint'
    if (!valid) return 'invalid'
    if (failed) return 'check_failed'
    if (!checked) return 'checking'
    return checked.available ? 'available' : checked.reason || 'invalid'
  }
  const state = checkState()
  const reset = () => {
    setError('')
    setCreated(undefined)
  }

  return (
    <S.Section aria-labelledby="subsite-new">
      <S.Topline>
        <h2 id="subsite-new">
          <i aria-hidden="true" className="fas fa-plus" /> {label('new')}
        </h2>
        {!first && (
          <a href="#subsite-members">
            {label('jump')} <i className="fas fa-arrow-down" aria-hidden="true" />
          </a>
        )}
      </S.Topline>
      <form onSubmit={submit} onChange={reset} aria-busy={creating}>
        <C.SettingsFields disabled={busy}>
          <div>
            <C.Label htmlFor="subsite-slug">{label('slug')}</C.Label>
            <C.Input
              id="subsite-slug"
              dir="ltr"
              autoComplete="off"
              autoCapitalize="none"
              spellCheck={false}
              placeholder="f0921"
              aria-describedby="subsite-status"
              aria-invalid={!!slug && (!valid || checked?.available === false)}
              required
              value={slug}
              onChange={e => {
                setSlug(e.target.value)
                setCheck(undefined)
                setFailed(false)
              }}
            />
            <S.Status id="subsite-status" role="status" data-state={state}>
              {state === 'available' && <i className="fas fa-check-circle" aria-hidden="true" />}
              {label(state)}
              {failed && (
                <S.Quiet type="button" onClick={retry}>
                  {label('retry')}
                </S.Quiet>
              )}
            </S.Status>
            <Addresses
              domain={checked?.domain || created?.domain || '….' + base}
              media={checked?.media_domain || created?.media_domain || 'media-….' + base}
            />
          </div>
          <div>
            <C.Label htmlFor="subsite-title">{label('title_label')}</C.Label>
            <C.Input id="subsite-title" required value={title} aria-invalid={titleTooLong} onChange={e => setTitle(e.target.value)} />
            {titleTooLong && (
              <S.Status data-state="invalid" role="alert">
                {label('title')}
              </S.Status>
            )}
            <C.Label htmlFor="subsite-owner">{label('owner_label')}</C.Label>
            <C.Input
              id="subsite-owner"
              aria-describedby="subsite-owner-hint"
              required
              autoCapitalize="none"
              spellCheck={false}
              autoComplete="off"
              placeholder={label('username_hint')}
              value={owner}
              onChange={e => setOwner(e.target.value)}
            />
            <p id="subsite-owner-hint">{label('owner_hint')}</p>
          </div>
        </C.SettingsFields>
        <S.Note>
          <i aria-hidden="true" className="fas fa-info-circle" /> {label(base === 'localhost' ? 'local_dns' : 'dns')}
        </S.Note>
        {error && <C.Notice>{error}</C.Notice>}
        {created && (
          <C.Notice id="subsite-created" $kind="ok">
            {label('created', { host: created.domain })}
          </C.Notice>
        )}
        <C.Button id="subsite-create" type="submit" disabled={!ready}>
          {label(creating ? 'creating' : 'create')}
          <i className="fas fa-arrow-right" aria-hidden="true" />
        </C.Button>
      </form>
    </S.Section>
  )
}

export default function ConsoleSubsites() {
  const [data, setData] = React.useState<Subsites>()
  const [error, setError] = React.useState('')
  const [revision, setRevision] = React.useState(0)
  const [selected, setSelected] = React.useState<number>()
  const [busy, setBusy] = React.useState(false)

  React.useEffect(() => {
    const controller = new AbortController()
    getSubsites(controller.signal)
      .then(result => {
        if (controller.signal.aborted) return
        setData(result)
        setSelected(result.sites[0]?.id)
      })
      .catch(err => {
        if (controller.signal.aborted) return
        setError(label(err instanceof APIError && [401, 403, 404].includes(err.status) ? 'denied' : 'load_failed'))
      })
    return () => controller.abort()
  }, [revision])

  function created(site: Subsite) {
    setData(current => current && { ...current, sites: [site, ...current.sites] })
    setSelected(site.id)
  }

  const site = data?.sites.find(entry => selected === entry.id)

  return (
    <S.Surface id="subsite-console">
      <Header domain={data?.base_domain} />
      {error ? (
        <>
          <C.Notice>{error}</C.Notice>
          <C.Button
            onClick={() => {
              setError('')
              setRevision(v => v + 1)
            }}
          >
            {label('retry')}
          </C.Button>
        </>
      ) : data ? (
        <S.Layout>
          <Provision first={!site} base={data.base_domain} busy={busy} setBusy={setBusy} onCreated={created} />
          {site && (
            <S.Section aria-labelledby="subsite-members">
              <h2 id="subsite-members" tabIndex={-1}>
                <i className="fas fa-user-tag" aria-hidden="true" /> {label('members')}
              </h2>
              <S.Target>
                <C.Label htmlFor="subsite-select">{label('target')}</C.Label>
                <a href={siteLink(site.domain)} target="_blank" rel="noopener noreferrer">
                  {label('open')} <i aria-hidden="true" className="fas fa-external-link-alt" />
                </a>
              </S.Target>
              <C.Input as="select" id="subsite-select" disabled={busy} value={site.id} onChange={e => setSelected(Number(e.target.value))}>
                {data.sites.map(s => (
                  <option key={s.id} value={s.id}>
                    {s.domain} · {s.title}
                  </option>
                ))}
              </C.Input>
              <SubsiteRoles key={site.id} site={site} busy={busy} setBusy={setBusy} />
            </S.Section>
          )}
          <SandboxQuotas />
        </S.Layout>
      ) : (
        <C.Loading>{label('loading')}</C.Loading>
      )}
    </S.Surface>
  )
}
