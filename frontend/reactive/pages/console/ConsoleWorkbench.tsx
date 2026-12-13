import * as React from 'react'
import { Link } from 'react-router-dom'
import styled from 'styled-components'
import { ConsoleOverview } from '~api/console'
import { callModule } from '~api/modules'
import { APIError } from '~util/fetch-util'
import { t } from '~util/i18n'
import * as Styled from './Console.styles'

const label = (key: string) => t('console.workbench.' + key)

const groups = [
  {
    key: 'wiki',
    entries: [
      ['themes', 'palette'],
      ['site', 'sliders-h'],
      ['home', 'home'],
      ['top', 'window-maximize'],
      ['side', 'columns'],
      ['adminlog', 'history', 'admin-log'],
      ['subsites', 'sitemap'],
    ],
  },
  {
    key: 'community',
    entries: [
      ['users', 'users'],
      ['roles', 'user-shield'],
      ['levels', 'layer-group'],
      ['invites', 'link'],
      ['reports', 'flag'],
      ['tickets', 'inbox'],
      ['forum', 'comments'],
      ['forumposts', 'comment-dots', 'forum-posts'],
    ],
  },
  {
    key: 'content',
    entries: [
      ['pages', 'clock'],
      ['pagecats', 'folder-open', 'page-categories'],
      ['tags', 'tags'],
      ['blog', 'newspaper'],
    ],
  },
]

const Workbench = styled.section`
  margin-top: 24px;
  container-type: inline-size;
  header,
  form {
    display: flex;
    align-items: center;
    gap: 10px;
    flex-wrap: wrap;
  }
  header {
    justify-content: space-between;
    margin-bottom: 14px;
  }
  h2 {
    margin: 0;
    font-size: 18px;
  }
  header label {
    position: relative;
    width: min(100%, 16rem);
  }
  header label i {
    position: absolute;
    inset: 50% auto auto 13px;
    transform: translateY(-50%);
    color: var(--muted);
    pointer-events: none;
  }
  && header label input[type='search'] {
    width: 100%;
    padding-inline-start: 36px;
  }
  > p[role='status'] {
    color: var(--muted);
    text-align: center;
    padding: 18px;
    background: var(--wash);
    border-radius: 9px;
  }
  form {
    margin-top: 12px;
    padding: 12px;
    background: var(--wash);
    border-radius: 10px;
  }
  form input {
    flex: 1 1 14em;
    min-width: 0;
  }
  section {
    --tone: var(--accent);
    --tint: #edf2ff;
    padding: 16px 0;
    border-top: 1px solid var(--line);
  }
  section:last-child {
    padding-bottom: 0;
  }
  section[data-group='community'] {
    --tone: #087667;
    --tint: #e2f6f1;
  }
  section[data-group='content'] {
    --tone: #7545a8;
    --tint: #f3edff;
  }
  h3 {
    display: flex;
    align-items: center;
    gap: 8px;
    margin: 0 0 10px;
    &::before {
      content: '';
      width: 3px;
      height: 1em;
      border-radius: 2px;
      background: currentColor;
    }
    color: var(--tone);
    font-size: 14px;
  }
  nav {
    display: grid;
    grid-template-columns: repeat(4, minmax(0, 1fr));
    gap: 8px;
  }
  section[data-group='wiki'] nav {
    grid-template-columns: repeat(3, minmax(0, 1fr));
  }
  @container (min-width: 940px) {
    section[data-group='wiki'] nav {
      grid-template-columns: repeat(6, minmax(0, 1fr));
    }
  }
  nav a {
    display: flex;
    align-items: center;
    gap: 9px;
    min-height: 48px;
    padding: 7px;
    color: var(--ink);
    background: #fff;
    text-decoration: none;
    border: 1px solid var(--line);
    border-radius: 9px;
    transition:
      background 160ms,
      border-color 160ms;
  }
  nav i {
    flex: 0 0 32px;
    text-align: center;
    line-height: 32px;
    border-radius: 9px;
    color: var(--tone);
    background: var(--tint);
    transition: transform 180ms ease;
  }
  nav a:is(:hover, :focus-visible) {
    color: var(--tone);
    border-color: var(--tone);
    background: var(--tint);
  }
  nav a:is(:hover, :focus-visible) i {
    transform: translateY(-2px);
  }
  @media (prefers-reduced-motion: reduce) {
    nav a,
    nav i {
      transition: none;
    }
    nav a:is(:hover, :focus-visible) i {
      transform: none;
    }
  }
  @container (max-width: 600px) {
    section[data-group] nav {
      grid-template-columns: repeat(2, minmax(0, 1fr));
    }
    nav a {
      font-size: 13px;
      gap: 5px;
    }
    header label {
      width: 100%;
    }
    form label {
      flex-basis: 100%;
    }
    form input {
      flex-basis: 8em;
    }
    form button {
      flex-grow: 1;
    }
  }
  @container (max-width: 300px) {
    form input {
      flex-basis: 100%;
    }
    nav i {
      flex-basis: 22px;
      line-height: 26px;
    }
    nav a {
      padding: 5px;
    }
  }
  @container (max-width: 230px) {
    section[data-group] nav {
      grid-template-columns: minmax(0, 1fr);
    }
  }
`

function CreatePage() {
  const [name, setName] = React.useState('')
  const [busy, setBusy] = React.useState(false)
  const [error, setError] = React.useState('')
  const active = React.useRef(false)
  React.useEffect(() => {
    active.current = true
    return () => {
      active.current = false
    }
  }, [])

  async function create(event: React.FormEvent) {
    event.preventDefault()
    if (busy || !name.trim()) return
    setBusy(true)
    setError('')
    try {
      const result = await callModule<{ url: string }>({
        module: 'newpage',
        method: 'check',
        params: { new_fullname: name.trim(), category: '' },
      })
      if (active.current) window.location.assign(result.url)
    } catch (err) {
      if (!active.current) return
      setError(err instanceof APIError ? err.error : t('articles.newpage.create-failed'))
      setBusy(false)
    }
  }

  return (
    <>
      <form onSubmit={create} aria-busy={busy}>
        <label htmlFor="workbench-page">{label('create')}</label>
        <Styled.Input
          id="workbench-page"
          disabled={busy}
          value={name}
          placeholder={label('name')}
          onChange={event => {
            setName(event.target.value)
            setError('')
          }}
        />
        <Styled.Button type="submit" disabled={busy || !name.trim()}>
          {label('open')}
        </Styled.Button>
      </form>
      {error && <Styled.Notice>{error}</Styled.Notice>}
    </>
  )
}

export default function ConsoleWorkbench({ stats }: { stats: ConsoleOverview }) {
  const [query, setQuery] = React.useState('')
  const term = query.trim().toLowerCase()
  const matches = (...terms: string[]) => terms.join(' ').toLowerCase().includes(term)
  const sections = groups.map(group => {
    const tools = group.entries
      .map(([key, icon, path = key]) => {
        const page = key === 'home' || key === 'top' || key === 'side' ? stats.edit_pages[key] : undefined
        if (!page && !stats.tools.includes(key)) return null
        const name = page || key === 'blog' || key === 'pages' ? label(key) : t('console.nav.' + key)
        if (!matches(name, key, label(group.key), page || '', key === 'pages' ? t('console.nav.pages') : '')) return null
        const content = (
          <>
            <i aria-hidden="true" className={'fas fa-' + icon} />
            {name}
          </>
        )
        return page || key === 'blog' ? (
          <a key={key} href={page ? '/' + encodeURIComponent(page).replace(/%3A/g, ':') + '/edit/true' : '/-/blog'} title={page}>
            {content}
          </a>
        ) : (
          <Link key={key} to={'/console/' + path}>
            {content}
          </Link>
        )
      })
      .filter(Boolean)
    const create = group.key === 'content' && stats.tools.includes('create') && matches(label('create'), label('content'), 'create')
    if (!tools.length && !create) return null
    return (
      <section key={group.key} data-group={group.key}>
        <h3>{label(group.key)}</h3>
        {!!tools.length && <nav aria-label={label(group.key)}>{tools}</nav>}
        {create && <CreatePage />}
      </section>
    )
  })
  return (
    <Workbench aria-labelledby="workbench-title">
      <header>
        <h2 id="workbench-title">{label('title')}</h2>
        <label>
          <i aria-hidden="true" className="fas fa-search" />
          <Styled.Input
            type="search"
            aria-label={label('filter')}
            placeholder={label('filter')}
            value={query}
            onChange={event => setQuery(event.target.value)}
          />
        </label>
      </header>
      {sections}
      {!sections.some(Boolean) && <p role="status">{label('none')}</p>}
    </Workbench>
  )
}
