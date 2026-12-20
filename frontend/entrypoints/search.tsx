import * as React from 'react'
import { useEffect, useId, useRef, useState } from 'react'
import { highlightWords } from '~util/highlight-words'
import { t } from '~util/i18n'
import Loader from '~util/loader'
import { emptySearch, isSiteSearchPath, readSiteSearch, SearchCriteria, siteSearchURL } from '~util/site-search'
import { searchModule, SearchResultItem } from '../api/search-module'
import useConstCallback from '../util/const-callback'
import formatDate from '../util/date-format'
import SearchSuggestInput from './search-suggest'

interface Props {
  placeholder?: string
  tags?: string
  category?: string
  q?: string
  author?: string
  datefrom?: string
  dateto?: string
  ownsAddress?: boolean
  defaultQ?: string
}

function filterCount({ author, tags, category, datefrom, dateto }: SearchCriteria): number {
  return [author, tags, category, datefrom, dateto].filter(value => value.trim()).length
}

function parseTime(s: string | null): Date | null {
  if (!s) return null
  let str = s.trim().replace(' ', 'T')
  if (!/[zZ]|[+-]\d{2}:?\d{2}$/.test(str)) str += 'Z'
  const d = new Date(str)
  return isNaN(d.getTime()) ? null : d
}

function relTime(s: string | null): string {
  const d = parseTime(s)
  if (!d) return ''
  let diff = Math.floor((Date.now() - d.getTime()) / 1000)
  if (diff < 0) diff = 0
  const year = 31536000,
    month = 2592000,
    day = 86400,
    hour = 3600,
    min = 60
  if (diff >= year) return t('search.years-ago', { count: Math.floor(diff / year) })
  if (diff >= month) return t('search.months-ago', { count: Math.floor(diff / month) })
  if (diff >= day) return t('search.days-ago', { count: Math.floor(diff / day) })
  if (diff >= hour) return t('search.hours-ago', { count: Math.floor(diff / hour) })
  if (diff >= min) return t('search.minutes-ago', { count: Math.floor(diff / min) })
  return t('search.just-now')
}

function preciseTime(s: string | null): string {
  const d = parseTime(s)
  return d ? formatDate(d, t('search.date-format')) : ''
}

const SearchModule: React.FC<Props> = ({
  placeholder,
  tags: defaultTags,
  category: defaultCategory,
  q: initialQ,
  author: initialAuthor,
  datefrom: initialDateFrom,
  dateto: initialDateTo,
  ownsAddress = false,
  defaultQ,
}) => {
  const defaults = { ...emptySearch, q: defaultQ || '', tags: defaultTags || '', category: defaultCategory || '' }
  const [criteria, setCriteria] = useState<SearchCriteria>(() => ownsAddress
    ? readSiteSearch(new URL(location.href), defaults)
    : { ...defaults, q: initialQ || '', author: initialAuthor || '', datefrom: initialDateFrom || '', dateto: initialDateTo || '' })
  const { q, author, tags, category, datefrom: dateFrom, dateto: dateTo, scope } = criteria
  const [filtersOpen, setFiltersOpen] = useState(() => filterCount(criteria) > 0)
  const filtersId = useId()
  const activeFilters = filterCount(criteria)
  const addressDirty = useRef(false)

  const [results, setResults] = useState<SearchResultItem[]>([])
  const [loading, setLoading] = useState(false)
  const [loadingMore, setLoadingMore] = useState(false)
  const [hasMore, setHasMore] = useState(false)
  const [total, setTotal] = useState(0)
  const [error, setError] = useState<string | null>(null)
  const [searched, setSearched] = useState(false)

  const seq = useRef(0)
  const input = useRef<HTMLInputElement>(null)
  const hasCriteria = !!(q.trim() || author.trim() || tags.trim() || category.trim() || dateFrom || dateTo)
  const invalidDates = !!(dateFrom && dateTo && dateFrom > dateTo)

  const persistAddress = useConstCallback((next: SearchCriteria) => {
    if (!ownsAddress || !isSiteSearchPath(location.pathname)) return
    const current = new URL(location.href)
    const url = siteSearchURL(current, next, defaults)
    if (url.href === current.href) return
    try {
      // Each established search replaces this page entry; typing is not navigation.
      history.replaceState(history.state, '', url)
    } catch {
      // The search still works in contexts that restrict history mutations.
    }
  })
  const restoreAddress = useConstCallback(() => {
    if (!isSiteSearchPath(location.pathname)) return
    const restored = readSiteSearch(new URL(location.href), defaults)
    addressDirty.current = false
    setCriteria(restored)
    setFiltersOpen(filterCount(restored) > 0)
  })
  useEffect(() => {
    if (!ownsAddress) return
    window.addEventListener('popstate', restoreAddress)
    return () => window.removeEventListener('popstate', restoreAddress)
  }, [ownsAddress, restoreAddress])

  const change = (field: keyof SearchCriteria, value: string) => {
    if (criteria[field] === value) return
    addressDirty.current = true
    setCriteria(previous => ({ ...previous, [field]: value }))
  }

  const reset = () => {
    addressDirty.current = false
    persistAddress(emptySearch)
    setCriteria(emptySearch)
    input.current?.focus()
  }

  const runSearch = useConstCallback(async (offset: number, append: boolean) => {
    const my = ++seq.current
    if (append) setLoadingMore(true)
    else setLoading(true)
    setError(null)
    try {
      const resp = await searchModule({
        q: q.trim(),
        author: author.trim(),
        tags: tags.trim(),
        category: category.trim(),
        datefrom: dateFrom,
        dateto: dateTo,
        scope,
        offset,
      })
      if (my !== seq.current) return
      setResults(prev => (append ? [...prev, ...resp.results] : resp.results))
      setHasMore(resp.hasMore)
      setTotal(resp.total)
      setSearched(true)
    } catch (e: any) {
      if (my !== seq.current) return
      setError(e?.message || t('search.failed'))
    } finally {
      if (my === seq.current) {
        setLoading(false)
        setLoadingMore(false)
      }
    }
  })

  useEffect(() => {
    // Invalidate any old page of results before the debounce, including a
    // pending 'load more'. Empty criteria should never leave a spinner behind.
    seq.current++
    setResults([])
    setHasMore(false)
    setTotal(0)
    setSearched(false)
    setLoadingMore(false)
    setError(null)
    setLoading(hasCriteria && !invalidDates)
    const syncAddress = () => {
      if (!addressDirty.current) return
      addressDirty.current = false
      persistAddress(criteria)
    }
    if (!hasCriteria || invalidDates) {
      syncAddress()
      return
    }
    const timer = setTimeout(() => {
      syncAddress()
      runSearch(0, false)
    }, 300)
    return () => {
      clearTimeout(timer)
      seq.current++
    }
  }, [criteria, hasCriteria, invalidDates, persistAddress, runSearch])

  const onLoadMore = useConstCallback(() => runSearch(results.length, true))

  return (
    <div className="w-search" role="search" aria-label={t('search.label')}>
      <div className="w-search-box">
        <input
          className="w-search-input"
          ref={input}
          type="search"
          aria-label={t('search.label')}
          value={q}
          placeholder={placeholder || t('search.placeholder')}
          onChange={e => change('q', e.target.value)}
        />
        <div className="w-search-scope" role="radiogroup" aria-label={t('search.scope')}>
          {(['', 'all'] as const).map(value => (
            <button
              key={value || 'site'}
              type="button"
              role="radio"
              aria-checked={scope === value}
              className="w-search-scope-option"
              onClick={() => change('scope', value)}
            >
              {t(value ? 'search.scope-all' : 'search.scope-site')}
            </button>
          ))}
        </div>
        <button className="w-search-reset" type="button" disabled={!hasCriteria && !q && !tags && !author && !category} onClick={reset}>
          {t('search.reset')}
        </button>
      </div>

      <button
        className="w-search-filter-toggle"
        type="button"
        aria-expanded={filtersOpen}
        aria-controls={filtersId}
        aria-label={activeFilters ? t('search.filters-active', { count: activeFilters }) : undefined}
        onClick={() => setFiltersOpen(open => !open)}
      >
        <span>{t('search.filters')}</span>
        {!!activeFilters && <span className="w-search-filter-count" aria-hidden="true">{activeFilters}</span>}
        <svg aria-hidden="true" viewBox="0 0 16 16" width="14" height="14" fill="none">
          <path d="m4 6 4 4 4-4" stroke="currentColor" strokeWidth="1.6" strokeLinecap="round" strokeLinejoin="round" />
        </svg>
      </button>
      <div id={filtersId} className="w-search-filters" data-open={filtersOpen} role="group" aria-label={t('search.filters')}>
        <SearchSuggestInput field="author" value={author} placeholder={t('search.author-placeholder')} onChange={value => change('author', value)} />
        <SearchSuggestInput field="tags" value={tags} placeholder={t('search.tags-placeholder')} onChange={value => change('tags', value)} />
        <SearchSuggestInput field="category" value={category} placeholder={t('search.category-placeholder')} onChange={value => change('category', value)} />
        <div className="w-search-dates">
          <label className="w-search-date-field">
            <span>{t('search.date-from')}</span>
            <input
              className="w-search-filter w-search-date"
              type="date"
              aria-invalid={invalidDates}
              value={dateFrom}
              onChange={e => change('datefrom', e.target.value)}
            />
          </label>
          <label className="w-search-date-field">
            <span>{t('search.date-to')}</span>
            <input
              className="w-search-filter w-search-date"
              type="date"
              aria-invalid={invalidDates}
              value={dateTo}
              onChange={e => change('dateto', e.target.value)}
            />
          </label>
        </div>
      </div>

      {invalidDates && (
        <div className="w-search-error" role="alert">
          {t('search.date-error')}
        </div>
      )}
      {error && (
        <div className="w-search-error" role="alert">
          {error}
          {!results.length && (
            <button className="w-search-retry" type="button" onClick={() => runSearch(0, false)}>
              {t('search.retry')}
            </button>
          )}
        </div>
      )}
      {!hasCriteria && <div className="w-search-empty">{t('search.idle')}</div>}
      <div className="w-search-status" role="status">
        {loading || loadingMore
          ? t('search.loading')
          : searched && !results.length && !error
            ? t('search.empty')
            : !!results.length
              ? t('search.total', { total })
              : null}
      </div>

      {loading ? (
        <Loader className="w-search-loader" />
      ) : searched && !results.length && !error ? (
        <div className="w-search-empty">{t('search.no-results-help')}</div>
      ) : (
        <>
          <div className="w-search-results">
            {results.map((r, i) => (
              <div className="w-search-result" key={`${r.url}-${i}`}>
                <a className="w-search-result-link" href={r.url} aria-labelledby={`${filtersId}-result-${i}`}>
                  <span className="w-search-result-title" id={`${filtersId}-result-${i}`}>
                    {highlightWords(r.title || t('search.untitled'), r.words)}
                  </span>
                  {r.excerpt && <span className="w-search-result-excerpt">{highlightWords(r.excerpt, r.words)}</span>}
                </a>
                <div className="w-search-result-meta">
                  {r.site && <span className="w-search-result-site">{r.site}</span>}
                  {r.category && (
                    <span className="w-search-result-category">
                      {t('search.category-label', { category: r.category === '_default' ? t('search.category-default') : r.category })}
                    </span>
                  )}
                  {r.author && (
                    <a className="w-search-result-author" href={r.author.url}>
                      {r.author.name}
                    </a>
                  )}
                  {r.createdAt && (
                    <time className="w-search-result-date" dateTime={parseTime(r.createdAt)?.toISOString()} title={preciseTime(r.createdAt)}>
                      {t('search.created', { when: relTime(r.createdAt) })}
                    </time>
                  )}
                  {r.updatedAt && (
                    <time className="w-search-result-date" dateTime={parseTime(r.updatedAt)?.toISOString()} title={preciseTime(r.updatedAt)}>
                      {t('search.updated', { when: relTime(r.updatedAt) })}
                    </time>
                  )}
                  {r.rating && <span className="w-search-result-rating">{r.rating}</span>}
                  <span className="w-search-result-comments">{t('search.comment-count', { count: r.comments ?? 0 })}</span>
                  {!!r.tags.length && <span className="w-search-result-tags">{r.tags.join(' ')}</span>}
                </div>
              </div>
            ))}
          </div>
          {loadingMore && <Loader className="w-search-loader" />}
          {hasMore && !loadingMore && (
            <button type="button" className="w-search-more" onClick={onLoadMore}>
              {t('search.load-more')}
            </button>
          )}
        </>
      )}
    </div>
  )
}

export default SearchModule
