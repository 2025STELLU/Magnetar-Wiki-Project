import { isSiteSearchPath } from '~util/site-search'

// Keep the original page structure available for community themes.
export function makeReader() {
  if (!document.body.classList.contains('mw-reader')) return
  const tools = document.getElementById('mw-reader-tools')!
  const focus = document.getElementById('mw-focus-toggle')!
  const search = document.querySelector<HTMLInputElement>('#search-top-box-input')!
  const outline = tools.querySelector<HTMLDetailsElement>('#mw-outline')!
  const create = tools.querySelector<HTMLDetailsElement>('#mw-create')!
  const side = document.getElementById('side-bar')!
  const opener = tools.querySelector<HTMLButtonElement>('#mw-nav-toggle')
  const closer = side.querySelector<HTMLButtonElement>('#mw-nav-close')
  const shade = document.getElementById('mw-shade')!
  const mobile = matchMedia('(max-width: 800px)')
  const main = document.getElementById('main-content')!
  const options = document.getElementById('page-options-container')
  const sidebarKey = 'magnetar.reader.sidebar'
  let desktopOpen = true
  let drawerOpen = false
  let focused = false
  try {
    desktopOpen = localStorage.getItem(sidebarKey) !== 'closed'
  } catch {
    // Private mode may not have a storage area.
  }

  const sync = (animate = true) => {
    const modal = mobile.matches && drawerOpen
    const expanded = !!opener && !focused && (mobile.matches ? drawerOpen : desktopOpen)
    // Initial layout and breakpoint changes must not replay the toggle.
    document.body.classList.toggle('mw-nav-motion', animate)
    document.body.classList.toggle('mw-reading', focused)
    document.body.classList.toggle('mw-drawer', modal)
    // CSS can keep the outgoing drawer painted briefly. Make it noninteractive
    // immediately, even if another click reverses the transition.
    side.toggleAttribute('inert', !expanded)
    side.hidden = !expanded
    shade.hidden = !modal
    if (closer) closer.hidden = !mobile.matches
    opener?.setAttribute('aria-expanded', String(expanded))
    focus.setAttribute('aria-pressed', String(focused))
    // Only the temporary mobile drawer is modal. The desktop sidebar never
    // interferes with keyboard access to the article.
    for (const id of ['header', 'mw-reader-tools', 'main-content', 'footer', 'license-area', 'mw-skip']) {
      document.getElementById(id)?.toggleAttribute('inert', modal)
    }
    if (modal) {
      side.setAttribute('role', 'dialog')
      side.setAttribute('aria-modal', 'true')
      closer?.focus({ preventScroll: true })
    } else {
      side.setAttribute('role', 'navigation')
      side.removeAttribute('aria-modal')
    }
  }
  const dismiss = () => {
    drawerOpen = false
    sync()
    opener?.focus({ preventScroll: true })
  }
  const toggleSidebar = () => {
    if (mobile.matches) {
      drawerOpen = true
    } else {
      desktopOpen = focused || !desktopOpen
      try {
        localStorage.setItem(sidebarKey, desktopOpen ? 'open' : 'closed')
      } catch {
        // Toggling still works without persistence.
      }
    }
    focused = false
    sync()
  }
  opener?.addEventListener('click', toggleSidebar)
  closer?.addEventListener('click', dismiss)
  shade.addEventListener('click', dismiss)
  side.addEventListener('click', e => {
    if (drawerOpen && e.target instanceof Element && e.target.closest('a[href]')) dismiss()
  })
  mobile.addEventListener('change', () => {
    const restore = drawerOpen || side.contains(document.activeElement)
    drawerOpen = false
    sync(false)
    if (restore) opener?.focus({ preventScroll: true })
  })
  focus.addEventListener('click', () => {
    focused = !focused
    sync()
  })
  search.setAttribute('aria-keyshortcuts', '/')
  document.addEventListener('keydown', e => {
    if (e.defaultPrevented || e.isComposing || e.altKey || e.metaKey || e.ctrlKey) return
    if (e.key === 'Escape') {
      if (drawerOpen) dismiss()
      else if (outline.open || create.open) {
        const current = outline.open ? outline : create
        current.open = false
        current.querySelector('summary')?.focus()
      } else if (e.target === search) search.blur()
      else if (opener && !side.hidden && (e.target === opener || side.contains(document.activeElement))) {
        toggleSidebar()
        opener.focus({ preventScroll: true })
      }
      return
    }
    if (e.key !== '/' || drawerOpen || !(e.target instanceof HTMLElement)) return
    if (e.target.isContentEditable || e.target.closest('input,textarea,select,[role=textbox],[role=dialog],.monaco-editor')) return
    if (document.querySelector('#w-modals:not(:empty),dialog[open]')) return
    e.preventDefault()
    search.focus()
    search.select()
  })

  // Current-page styling is separate from hover and never changes link targets.
  let currentPath = location.pathname
  const canonical = document.querySelector<HTMLLinkElement>('link[rel="canonical"]')
  if (currentPath === '/' && canonical) {
    try { currentPath = new URL(canonical.href).pathname } catch { /* Keep the root alias. */ }
  }
  for (const link of document.querySelectorAll<HTMLAnchorElement>('#top-bar a[href],#side-bar a[href]')) {
    const samePage = link.pathname === location.pathname || link.pathname === currentPath
    const searchPage = isSiteSearchPath(currentPath) && link.pathname === '/search:site'
    if (link.origin === location.origin && (samePage || searchPage) && !link.hash && !link.search) {
      link.setAttribute('aria-current', 'page')
    }
  }
  const headings = main.querySelectorAll<HTMLElement>('#page-content :is(h1,h2,h3,h4,h5,h6)')
  if (headings.length > 1) {
    const nav = outline.querySelector('nav')!
    const links = document.createDocumentFragment()
    headings.forEach((heading, index) => {
      const title = heading.textContent?.trim()
      if (!title || heading.closest('[hidden],.w-forum-thread,.thread-container,.w-search-module')) return
      if (!heading.id) {
        let id = 'mw-heading-' + index
        while (document.getElementById(id)) id += '-'
        heading.id = id
      }
      const link = document.createElement('a')
      link.href = '#' + encodeURIComponent(heading.id)
      link.textContent = title
      link.dataset.level = heading.tagName
      link.addEventListener('click', () => {
        outline.open = false
        if (!heading.hasAttribute('tabindex')) heading.tabIndex = -1
        heading.focus({ preventScroll: true })
      })
      links.append(link)
    })
    if (links.childElementCount > 1) {
      nav.append(links)
      outline.hidden = false
    }
  }
  if (options?.dataset.config) {
    try {
      create.hidden = JSON.parse(options.dataset.config).canCreateHere !== true
    } catch {
      // A malformed optional config must not break navigation.
    }
  }
  create.addEventListener('toggle', () => {
    if (create.open) create.querySelector<HTMLInputElement>('#mw-page-name')?.focus()
  })
  const closeOutside = (e: Event) => {
    for (const details of [outline, create]) {
      if (details.open && e.target instanceof Node && !details.contains(e.target)) details.open = false
    }
  }
  document.addEventListener('click', closeOutside)
  document.addEventListener('focusin', closeOutside)
  document.body.classList.add('mw-ready')
  tools.hidden = false
  sync(false)
}
