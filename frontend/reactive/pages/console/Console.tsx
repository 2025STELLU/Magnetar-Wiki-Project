import * as React from 'react'
import { Helmet } from 'react-helmet-async'
import { Route, Routes, useLocation, useNavigate } from 'react-router-dom'
import { useConfigContext } from '~reactive/config'
import { t } from '~util/i18n'
import * as Styled from './Console.styles'
import ConsoleAdminLog from './ConsoleAdminLog'
import { ConsoleNewBot, ConsoleNewUser } from './ConsoleCreateAccount'
import ConsoleDashboard from './ConsoleDashboard'
import ConsoleForum from './ConsoleForum'
import ConsoleForumPosts from './ConsoleForumPosts'
import ConsoleInvites from './ConsoleInvites'
import ConsoleLevels from './ConsoleLevels'
import { ConsoleMemberActivityRoute } from './ConsoleMemberActivity'
import ConsolePageCats from './ConsolePageCats'
import ConsolePages from './ConsolePages'
import ConsoleReports from './ConsoleReports'
import ConsoleRoles from './ConsoleRoles'
import ConsoleSite from './ConsoleSite'
import ConsoleSubsites from './ConsoleSubsites'
import ConsoleTags from './ConsoleTags'
import ConsoleThemes from './ConsoleThemes'
import ConsoleTickets from './ConsoleTickets'
import ConsoleUpdates, { ConsoleUpdateSummary } from './ConsoleUpdates'
import ConsoleUsers from './ConsoleUsers'

const groups = [
  { title: '', entries: [['overview', '', 'th-large', ConsoleDashboard]] },
  {
    title: 'content',
    entries: [
      ['pages', 'pages', 'file-alt', ConsolePages],
      ['pagecats', 'page-categories', 'folder-open', ConsolePageCats],
      ['tags', 'tags', 'tags', ConsoleTags],
      ['forum', 'forum', 'comments', ConsoleForum],
      ['forumposts', 'forum-posts', 'comment-dots', ConsoleForumPosts],
    ],
  },
  {
    title: 'people',
    entries: [
      ['users', 'users', 'users', ConsoleUsers],
      ['newuser', 'users/new', 'user-plus', ConsoleNewUser],
      ['newbot', 'users/bot', 'robot', ConsoleNewBot],
      ['roles', 'roles', 'user-shield', ConsoleRoles],
      ['levels', 'levels', 'layer-group', ConsoleLevels],
      ['invites', 'invites', 'link', ConsoleInvites],
    ],
  },
  {
    title: 'work',
    entries: [
      ['reports', 'reports', 'flag', ConsoleReports],
      ['tickets', 'tickets', 'inbox', ConsoleTickets],
      ['adminlog', 'admin-log', 'history', ConsoleAdminLog],
    ],
  },
  {
    title: 'system',
    entries: [
      ['site', 'site', 'sliders-h', ConsoleSite],
      ['themes', 'themes', 'palette', ConsoleThemes],
      ['updates', 'updates', 'sync', ConsoleUpdates],
      ['subsites', 'subsites', 'sitemap', ConsoleSubsites],
    ],
  },
] as const

type Entry = (typeof groups)[number]['entries'][number]
const allEntries: Entry[] = groups.flatMap(({ entries }) => entries as readonly Entry[])
const destination = (path: string) => (path ? '/console/' + path : '/console')
const label = (key: string) => t('console.nav.' + key)

const Console: React.FC = () => {
  const { pathname } = useLocation()
  const navigate = useNavigate()
  const { site, canManageSubsites, consoleTools, consoleTicketKinds } = useConfigContext()
  const entries = allEntries.filter(([key]) => {
    if (!consoleTools?.includes(key)) return false
    if (key === 'subsites') return canManageSubsites
    if (key === 'tickets') return !!consoleTicketKinds?.length
    return true
  })
  const [query, setQuery] = React.useState('')
  const [expanded, setExpanded] = React.useState(false)
  const main = React.useRef<HTMLElement>(null)
  const menu = React.useRef<HTMLButtonElement>(null)
  const search = React.useRef<HTMLInputElement>(null)
  const previous = React.useRef(pathname)
  const current = entries.find(([, path]) => destination(path) === pathname.replace(/\/$/, ''))
  const term = query.trim().toLowerCase()
  const matches = entries.filter(([key, path]) => (label(key) + ' ' + path + ' ' + key).toLowerCase().includes(term))

  const closeMenu = () => {
    setExpanded(false)
    setQuery('')
    main.current?.focus({ preventScroll: true })
  }

  React.useEffect(() => {
    if (previous.current === pathname) return
    previous.current = pathname
    setExpanded(false)
    setQuery('')
    main.current?.focus({ preventScroll: true })
    window.scrollTo(0, 0)
  }, [pathname])

  return (
    <Styled.Shell>
      <Helmet>
        <title>
          {current ? label(current[0]) + ' · ' : ''}
          {t('console.title')}
        </title>
      </Helmet>
      <Styled.Skip href="#console-main">{t('console.shell.skip')}</Styled.Skip>
      <Styled.Sidebar
        aria-label={t('console.title')}
        onKeyDown={event => {
          if (event.key !== 'Escape' || event.nativeEvent.isComposing) return
          if (query) {
            setQuery('')
            search.current?.focus()
          } else if (expanded) {
            setExpanded(false)
            menu.current?.focus()
          }
        }}
      >
        <Styled.Brand>
          <a href="/" title={t('console.shell.home')}>
            <img src="/-/static/images/magnetar-mark.svg" width="28" height="28" alt="" />
            <span>
              {site?.title || 'MagnetarWiki'}
              <small>{t('console.title')}</small>
            </span>
          </a>
          <button ref={menu} id="console-menu" aria-controls="console-sections" aria-expanded={expanded} onClick={() => setExpanded(!expanded)}>
            <i aria-hidden="true" className={expanded ? 'fas fa-times' : 'fas fa-bars'} />
            {t('console.shell.menu')}
          </button>
        </Styled.Brand>
        <Styled.Sections
          id="console-sections"
          $expanded={expanded}
          onKeyDown={event => {
            if (event.nativeEvent.isComposing || event.altKey || event.ctrlKey || event.metaKey || event.shiftKey) return
            const { key, target } = event
            if (key !== 'ArrowDown' && key !== 'ArrowUp' && key !== 'Home' && key !== 'End') return
            const fromSearch = target === search.current
            if (fromSearch && (key === 'Home' || key === 'End')) return
            const links = Array.from(event.currentTarget.querySelectorAll<HTMLAnchorElement>('[data-console-route]'))
            const index = links.findIndex(link => link === target)
            if (!links.length || (!fromSearch && index < 0)) return
            event.preventDefault()
            if (key === 'Home') links[0].focus()
            else if (key === 'End' || (fromSearch && key === 'ArrowUp')) links[links.length - 1].focus()
            else if (key === 'ArrowUp' && index === 0) search.current?.focus()
            else links[(index + (key === 'ArrowDown' ? 1 : -1)) % links.length].focus()
          }}
        >
          <div>
            <Styled.Find>
              <i aria-hidden="true" className="fas fa-search" />
              <input
                ref={search}
                id="console-find"
                aria-label={t('console.shell.search')}
                placeholder={t('console.shell.search')}
                value={query}
                onChange={e => setQuery(e.target.value)}
                onKeyDown={e => {
                  if (e.key === 'Enter' && !e.nativeEvent.isComposing && term && matches.length) {
                    e.preventDefault()
                    if (current?.[0] === matches[0][0]) closeMenu()
                    else navigate(destination(matches[0][1]))
                  }
                }}
              />
              {query && (
                <button
                  aria-label={t('console.shell.clear')}
                  onClick={() => {
                    setQuery('')
                    search.current?.focus()
                  }}
                >
                  <i aria-hidden="true" className="fas fa-times" />
                </button>
              )}
            </Styled.Find>
            {groups.map(({ title, entries }) => {
              const rows = (entries as readonly Entry[]).filter(entry => matches.includes(entry))
              if (!rows.length) return null
              return (
                <div key={title}>
                  {title && <Styled.Group>{t('console.shell.' + title)}</Styled.Group>}
                  {rows.map(([key, path, icon]) => (
                    <Styled.NavItem
                      key={key}
                      data-console-route=""
                      to={destination(path)}
                      aria-current={current?.[0] === key ? 'page' : undefined}
                      onClick={event => {
                        if (current?.[0] === key && event.button === 0 && !event.metaKey && !event.altKey && !event.ctrlKey && !event.shiftKey) {
                          event.preventDefault()
                          closeMenu()
                        }
                      }}
                    >
                      <i aria-hidden="true" className={'fas fa-' + icon} />
                      {label(key)}
                    </Styled.NavItem>
                  ))}
                </div>
              )
            })}
            {!matches.length && <Styled.Group role="status">{t('console.shell.empty')}</Styled.Group>}
            <Styled.Back href="/">
              <i aria-hidden="true" className="fas fa-arrow-left" />
              {t('console.shell.home')}
            </Styled.Back>
          </div>
        </Styled.Sections>
      </Styled.Sidebar>
      <Styled.Main id="console-main" tabIndex={-1} ref={main}>
        {consoleTools?.includes('updates') && current?.[0] !== 'updates' && <ConsoleUpdateSummary />}
        <Styled.Panel key={pathname}>
          <Routes>
            {consoleTools?.includes('users') && <Route path="users/activity" element={<ConsoleMemberActivityRoute />} />}
            {entries.map(([key, path, , Page]) =>
              path ? <Route key={key} path={path} element={<Page />} /> : <Route key={key} index element={<Page />} />,
            )}
            <Route
              path="*"
              element={
                <>
                  <Styled.H1>{t('console.shell.missing')}</Styled.H1>
                  <Styled.Shortcut to="/console">{label('overview')}</Styled.Shortcut>
                </>
              }
            />
          </Routes>
        </Styled.Panel>
      </Styled.Main>
    </Styled.Shell>
  )
}

export default Console
