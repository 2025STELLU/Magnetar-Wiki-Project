const reducedMotion = '(prefers-reduced-motion: reduce)'

export function prefersReducedMotion() {
  return window.matchMedia(reducedMotion).matches
}

// Animate the stage, not the tool. Padding, borders and the margins of the
// actual tool never impose a minimum height on a collapsing stage.
export function animatePanelHeight(stage: HTMLElement, from: number, to: number, closing = false) {
  return stage.animate(
    [{ height: from + 'px', overflow: 'clip' }, { height: to + 'px', overflow: 'clip' }],
    {
      duration: closing ? 230 : 195,
      easing: closing ? 'cubic-bezier(.38,0,.32,1)' : 'cubic-bezier(.25,.42,.25,1)',
      fill: 'both',
    },
  )
}

export function followPanelHeight(stage: HTMLElement, panel: HTMLElement, previous: number | null) {
  const reduced = window.matchMedia(reducedMotion)
  let motion: Animation | undefined
  const stop = () => {
    if (motion) {
      motion.onfinish = null
      motion.cancel()
      motion = undefined
    }
  }
  let target = stage.getBoundingClientRect().height
  const resize = (from: number) => {
    stop()
    target = stage.getBoundingClientRect().height
    if (
      !stage.animate || reduced.matches || panel.inert ||
      Math.abs(from - target) < 1 || panel.matches(':focus-within')
    ) return
    motion = animatePanelHeight(stage, from, target)
    motion.onfinish = stop
  }

  if (previous !== null) {
    // Do not replay the full entrance fade when switching an already open tool.
    panel.style.animationName = 'none'
    resize(previous)
  }

  let intrinsic = panel.getBoundingClientRect().height
  // Observe the intrinsic panel, not the animated stage. A fast loader
  // replacement can therefore retarget the animation from its painted height.
  const observer = typeof ResizeObserver === 'undefined' ? null : new ResizeObserver(() => {
    const measured = panel.getBoundingClientRect().height
    if (panel.inert || Math.abs(measured - intrinsic) < 1) return
    intrinsic = measured
    const from = motion ? stage.getBoundingClientRect().height : target
    resize(from)
  })
  observer?.observe(panel, { box: 'border-box' })
  panel.addEventListener('focusin', stop)
  const onPreference = () => { if (reduced.matches) stop() }
  reduced.addEventListener?.('change', onPreference)
  return {
    stop,
    resize,
    dispose() {
      observer?.disconnect()
      panel.removeEventListener('focusin', stop)
      reduced.removeEventListener?.('change', onPreference)
      stop()
    },
  }
}

// Bring the heading and the beginning of a tall tool into view, without
// centering the whole tool or moving an already visible panel.
export function revealPanel(panel: HTMLElement): () => void {
  const reduced = window.matchMedia(reducedMotion)
  const viewport = document.documentElement.clientHeight
  const min = 12
  const max = viewport - 16
  const rect = panel.getBoundingClientRect()
  if (rect.top >= min && rect.bottom <= max) return () => {}
  // Leave room for a short loading state to become the first tool section.
  const preview = Math.min(Math.max(rect.height, 150), 176, viewport / 2)
  const from = window.scrollY
  const delta = rect.top < min ? rect.top - min : Math.max(0, rect.top + preview - max)
  if (Math.abs(delta) < 2) return () => {}
  const to = from + delta
  const move = (top: number) => window.scrollTo({ top, behavior: 'instant' })
  if (reduced.matches) {
    move(to)
    return () => {}
  }
  const start = performance.now()
  let frame = 0
  const controller = new AbortController()
  const cleanup = () => {
    cancelAnimationFrame(frame)
    controller.abort()
  }
  const onPreference = () => {
    if (reduced.matches) {
      cleanup()
      move(to)
    }
  }
  function tick(now: number) {
    const progress = Math.max(0, Math.min((now - start) / 175, 1))
    move(from + delta * progress * progress * (3 - 2 * progress))
    if (progress < 1) frame = requestAnimationFrame(tick)
    else cleanup()
  }
  const options = { capture: true, passive: true, signal: controller.signal }
  window.addEventListener('wheel', cleanup, options)
  window.addEventListener('touchstart', cleanup, options)
  window.addEventListener('pointerdown', cleanup, options)
  window.addEventListener('keydown', cleanup, options)
  window.addEventListener('resize', cleanup, options)
  reduced.addEventListener?.('change', onPreference, { signal: controller.signal })
  frame = requestAnimationFrame(tick)
  return cleanup
}

export function keepTriggerVisible(trigger: HTMLElement | null) {
  if (!trigger?.isConnected || !trigger.getClientRects().length) return
  const rect = trigger.getBoundingClientRect()
  if (rect.top < 8 || rect.bottom > document.documentElement.clientHeight - 8) {
    trigger.scrollIntoView({ block: 'nearest', behavior: 'instant' })
  }
}
