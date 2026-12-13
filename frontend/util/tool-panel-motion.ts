// The panel itself is border-box. Keep the portal and its parent at their natural
// size and discard every temporary height as soon as the transition finishes.
export function followPanelHeight(panel: HTMLElement, previous: number | null) {
  if (!panel.animate) return
  const reduced = window.matchMedia('(prefers-reduced-motion: reduce)')
  let motion: Animation | undefined
  let target = panel.getBoundingClientRect().height

  // While height is animated a ResizeObserver sees our frames rather than
  // the natural size. Retarget immediately if a request replaces a loader.
  const content = new MutationObserver(() => {
    const from = panel.getBoundingClientRect().height
    stop()
    target = panel.getBoundingClientRect().height
    resize(from)
  })
  const stop = () => {
    content.disconnect()
    motion?.cancel()
    motion = undefined
  }
  const resize = (from: number) => {
    if (Math.abs(from - target) < 1 || reduced.matches || panel.inert || panel.matches(':focus-within')) return
    motion = panel.animate(
      [
        { height: from + 'px', overflow: 'clip' },
        { height: target + 'px', overflow: 'clip' },
      ],
      { duration: 195, easing: 'cubic-bezier(.22,.72,.22,1)' },
    )
    content.observe(panel, { childList: true, subtree: true })
    motion.onfinish = () => {
      if (motion?.playState === 'finished') content.disconnect()
    }
  }

  if (previous !== null) {
    // Replaying the full fade on each keyed remount flickers under rapid input.
    panel.style.animationName = 'none'
    resize(previous)
  }

  // Also cover later intrinsic changes, without reacting to our own frames.
  const observer = typeof ResizeObserver === 'undefined' ? null : new ResizeObserver(() => {
    if (motion?.playState === 'running' || motion?.pending) return
    const from = target
    target = panel.getBoundingClientRect().height
    resize(from)
  })
  observer?.observe(panel, { box: 'border-box' })
  panel.addEventListener('focusin', stop)
  reduced.addEventListener?.('change', stop)
  return () => {
    observer?.disconnect()
    panel.removeEventListener('focusin', stop)
    reduced.removeEventListener?.('change', stop)
    stop()
  }
}
