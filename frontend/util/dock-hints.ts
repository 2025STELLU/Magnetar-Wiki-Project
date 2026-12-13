import { hovertipContainer } from './hovertip'

// One anchored, non-tracking hint for the whole action dock. Dates, footnotes
// and authors' own Wikidot popovers keep their separate interaction patterns.
export function installDockHints(labels: Map<string, string>) {
  const dock = document.getElementById('page-options-container')
  if (!dock) return
  const tip = document.createElement('div')
  tip.id = 'mw-dock-hint'
  tip.className = 'hovertip mw-dock-hint'
  tip.setAttribute('role', 'tooltip')
  tip.setAttribute('aria-hidden', 'true')
  hovertipContainer().appendChild(tip)

  let active: HTMLElement | null = null
  let openTimer = 0
  let closeTimer = 0
  const controller = new AbortController()
  const { signal } = controller
  const dismiss = () => {
    window.clearTimeout(openTimer)
    window.clearTimeout(closeTimer)
    if (!active) return
    const descriptions = (active.getAttribute('aria-describedby') ?? '').split(/\s+/).filter(id => id && id !== tip.id)
    if (descriptions.length) active.setAttribute('aria-describedby', descriptions.join(' '))
    else active.removeAttribute('aria-describedby')
    tip.setAttribute('aria-hidden', 'true')
    active = null
  }

  const request = (node: HTMLElement, label: string, keyboard: boolean) => {
    window.clearTimeout(closeTimer)
    if (active === node) return
    dismiss()
    active = node
    openTimer = window.setTimeout(() => {
      if (!node.isConnected) return dismiss()
      const description = node.getAttribute('aria-describedby')
      node.setAttribute('aria-describedby', description ? description + ' ' + tip.id : tip.id)
      tip.textContent = label
      const rect = node.getBoundingClientRect()
      const width = tip.offsetWidth
      const height = tip.offsetHeight
      const edge = 8
      const gap = 9
      const top = rect.top - height - gap
      const bottom = rect.bottom + gap
      const x = rect.left + (rect.width - width) / 2
      const y = top >= edge ? top : bottom
      const clamp = (p: number, max: number) => Math.max(edge, Math.min(p, max - edge))
      tip.style.left = clamp(x, document.documentElement.clientWidth - width) + 'px'
      tip.style.top = clamp(y, window.innerHeight - height) + 'px'
      tip.style.setProperty('--mw-hint-offset', top >= edge ? '4px' : '-4px')
      tip.setAttribute('aria-hidden', 'false')
    }, keyboard ? 90 : 240)
  }

  const leave = () => {
    window.clearTimeout(openTimer)
    if (tip.getAttribute('aria-hidden') === 'true') dismiss()
    else closeTimer = window.setTimeout(dismiss, 125)
  }
  for (const [id, label] of labels) {
    const node = dock.querySelector<HTMLElement>('#' + id)
    if (!node) continue
    node.addEventListener('pointerenter', e => {
      if (e.pointerType !== 'touch') request(node, label, false)
    }, { signal })
    node.addEventListener('pointerleave', () => {
      if (active === node && !node.matches(':focus-visible')) leave()
    }, { signal })
    node.addEventListener('focus', () => {
      if (node.matches(':focus-visible')) request(node, label, true)
    }, { signal })
    node.addEventListener('blur', () => {
      if (active === node) dismiss()
    }, { signal })
  }

  tip.addEventListener('pointerenter', () => window.clearTimeout(closeTimer), { signal })
  tip.addEventListener('pointerleave', leave, { signal })
  document.addEventListener('keydown', e => {
    if (e.key === 'Escape') dismiss()
  }, { signal })
  document.addEventListener('pointerdown', dismiss, { capture: true, signal })
  dock.addEventListener('click', dismiss, { capture: true, signal })
  window.addEventListener('blur', dismiss, { signal })
  window.addEventListener('resize', dismiss, { signal })
  window.addEventListener('scroll', () => {
    // Focusing an offscreen action can scroll it into view before the hint opens.
    if (active && !active.matches(':focus-visible')) dismiss()
    else if (tip.getAttribute('aria-hidden') === 'false') dismiss()
  }, { capture: true, passive: true, signal })
  return () => {
    controller.abort()
    dismiss()
    tip.remove()
  }
}
