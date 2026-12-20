// highlight.js is the largest dependency the bundle has, and most pages carry
// no code at all. It loads the first time a code block shows up: the common
// languages first, the full set only when a block asks for one outside them.
type HLJS = typeof import('highlight.js').default

let common: Promise<HLJS> | null = null
let full: Promise<HLJS> | null = null

function loadCommon(): Promise<HLJS> {
  return (common ??= import('highlight.js/lib/common').then(m => m.default))
}

function loadFull(): Promise<HLJS> {
  return (full ??= import('highlight.js').then(m => m.default))
}

function requestedLanguage(node: HTMLElement): string | null {
  for (const cls of Array.from(node.classList)) {
    const m = /^(?:lang|language)-(.+)$/.exec(cls)
    if (m) return m[1]
  }
  return null
}

export function makeCodeBlock(node: HTMLElement) {
  // hack: mark node as already processed because it was
  if ((node as any)._blockcode) {
    return
  }
  ;(node as any)._blockcode = true
  // end hack

  loadCommon()
    .then(hljs => {
      const lang = requestedLanguage(node)
      if (lang && lang !== 'none' && !hljs.getLanguage(lang)) {
        return loadFull()
      }
      return hljs
    })
    .then(hljs => hljs.highlightElement(node))
    .catch(e => console.error('Failed to highlight code block', e))
}
