import { makeReader } from './reader'

// A menu entry that only opens its submenu is written without a link, so its
// label arrives as a bare text node that the theme's `li > a` rules cannot
// reach. Wrapping it produces the same element the linked form would have.
export function makeTopBar() {
  makeReader()
  for (const li of document.querySelectorAll('#top-bar li')) {
    const first = li.firstChild
    if (!first || first.nodeType !== Node.TEXT_NODE) continue

    const label = (first.textContent ?? '').trim()
    if (!label) continue

    const link = document.createElement('a')
    link.setAttribute('href', 'javascript:;')
    link.textContent = label
    li.replaceChild(link, first)
  }
  makeMenus()
}

// Keep real links intact; only non-navigating group labels are toggles.
function makeMenus() {
  const root = document.querySelector<HTMLElement>('.mw-reader #top-bar')
  if (!root) return
  root.querySelectorAll<HTMLAnchorElement>('li > a').forEach(anchor => {
    const menu = anchor.nextElementSibling
    if (!(menu instanceof HTMLUListElement)) return
    const item = anchor.parentElement!
    const href = anchor.getAttribute('href')
    const toggle = href === 'javascript:;' || href === '#'
    const expand = (open: boolean) => {
      item.classList.toggle('mw-menu-open', open)
      anchor.setAttribute('aria-expanded', String(open))
      if (open) {
        const box = menu.getBoundingClientRect()
        const shift = Math.min(0, window.innerWidth - 12 - box.right) + Math.max(0, 12 - box.left)
        if (shift) menu.style.translate = shift + 'px'
      } else menu.style.removeProperty('translate')
    }
    anchor.setAttribute('aria-expanded', 'false')
    if (toggle) {
      anchor.setAttribute('role', 'button')
      anchor.addEventListener('click', e => {
        e.preventDefault()
        expand(!item.classList.contains('mw-menu-open') || (e.detail > 0 && matchMedia('(hover:hover)').matches))
      })
    }
    item.addEventListener('pointerenter', e => {
      if (e.pointerType === 'mouse') expand(true)
    })
    item.addEventListener('pointerleave', e => {
      if (e.pointerType === 'mouse' && !menu.contains(document.activeElement)) expand(false)
    })
    item.addEventListener('keydown', e => {
      if (e.key === 'Escape' && item.classList.contains('mw-menu-open')) {
        e.stopPropagation()
        expand(false)
        anchor.focus()
      } else if (e.target === anchor && (e.key === 'ArrowDown' || (toggle && e.key === ' '))) {
        e.preventDefault()
        expand(true)
        menu.querySelector('a')?.focus()
      }
    })
    item.addEventListener('focusout', e => {
      if (!item.contains(e.relatedTarget as Node | null)) expand(false)
    })
    document.addEventListener('click', e => {
      if (item.classList.contains('mw-menu-open') && !item.contains(e.target as Node)) expand(false)
    })
  })
}
