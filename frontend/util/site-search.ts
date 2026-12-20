const searchPath = '/search:site'
const fields = ['q', 'author', 'tags', 'category', 'datefrom', 'dateto', 'scope'] as const

export type SearchCriteria = Record<(typeof fields)[number], string>

export const emptySearch: SearchCriteria = { q: '', author: '', tags: '', category: '', datefrom: '', dateto: '', scope: '' }

export function isSiteSearchPath(path: string): boolean {
  return path === searchPath || path.startsWith(searchPath + '/')
}

function decodePath(segment: string): string {
  try {
    return decodeURIComponent(segment)
  } catch {
    return segment
  }
}

// Older search links use Wikidot-style /q/term (/field/value) segments.
// Keep everything not owned by search, including a trailing bare parameter.
function readPath(path: string): { values: Partial<SearchCriteria>; rest: string[] } {
  const values: Partial<SearchCriteria> = {}
  const rest: string[] = []
  const segments = path === searchPath ? [] : path.slice(searchPath.length + 1).split('/')
  for (let i = 0; i < segments.length; i += 2) {
    const name = decodePath(segments[i]).toLowerCase()
    const field = fields.find(key => key === name)
    if (field) values[field] = decodePath(segments[i + 1] ?? '').trim()
    else if (segments[i] || segments[i + 1]) rest.push(...segments.slice(i, i + 2))
  }
  return { values, rest }
}

export function readSiteSearch(url: URL, defaults: SearchCriteria): SearchCriteria {
  const values = { ...defaults, ...readPath(url.pathname).values }
  for (const field of fields) {
    // An explicit empty value overrides a preset without mutating it.
    if (url.searchParams.has(field)) values[field] = url.searchParams.get(field)!.trim()
  }
  return values
}

export function siteSearchURL(url: URL, criteria: SearchCriteria, defaults: SearchCriteria): URL {
  const next = new URL(url)
  const { rest } = readPath(url.pathname)
  next.pathname = [searchPath, ...rest].join('/')
  for (const field of fields) {
    const value = criteria[field].trim()
    if (value === defaults[field].trim()) next.searchParams.delete(field)
    else next.searchParams.set(field, value)
  }
  return next
}
