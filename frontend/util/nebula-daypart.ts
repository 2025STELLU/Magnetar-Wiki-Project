export type NebulaDaypart = 'dawn' | 'day' | 'dusk' | 'night'

// This is a theme clock, not an estimate of the geographical sunrise.
export function nebulaDaypart(hour: number): NebulaDaypart {
  if (hour >= 5 && hour < 8) return 'dawn'
  if (hour >= 8 && hour < 17) return 'day'
  if (hour >= 17 && hour < 20) return 'dusk'
  return 'night'
}

export function startNebulaDaypart(header: HTMLElement) {
  // Date#getHours uses the browser's local clock. No timezone identifier,
  // location, request, cookie, storage or permission is needed.
  const update = () => {
    if (document.hidden) return
    const phase = nebulaDaypart(new Date().getHours())
    if (header.dataset.nebulaDaypart !== phase) header.dataset.nebulaDaypart = phase
  }
  update()
  document.addEventListener('visibilitychange', update)
  window.addEventListener('pageshow', update)
  window.setInterval(update, 30_000)
}
