import * as React from 'react'
import { useEffect, useRef, useState } from 'react'
import { highlightWords } from '~util/highlight-words'
import { t } from '~util/i18n'
import Loader from '~util/loader'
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
  return d ? formatDate(d) : ''
}

const SearchModule: React.FC<Props> = ({
  placeholder,
  tags: defaultTags,
  category: defaultCategory,
  q: initialQ,
  author: initialAuthor,
  datefrom: initialDateFrom,
  dateto: initialDateTo,
}) => {
  const [q, setQ] = useState(initialQ || '')
  const [author, setAuthor] = useState(initialAuthor || '')
  const [tags, setTags] = useState(defaultTags || '')
  const [category, setCategory] = useState(defaultCategory || '')
  const [dateFrom, setDateFrom] = useState(initialDateFrom || '')
  const [dateTo, setDateTo] = useState(initialDateTo || '')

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

  const reset = () => {
    setQ('')
    setTags('')
    setAuthor('')
    setCategory('')
    setDateFrom('')
    setDateTo('')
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
    if (!hasCriteria || invalidDates) return
    const timer = setTimeout(() => runSearch(0, false), 300)
    return () => {
      clearTimeout(timer)
      seq.current++
    }
  }, [q, author, tags, category, dateFrom, dateTo])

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
          onChange={e => setQ(e.target.value)}
        />
        <button className="w-search-reset" type="button" disabled={!hasCriteria && !q && !tags && !author && !category} onClick={reset}>
          {t('search.reset')}
        </button>
      </div>

      <div className="w-search-filters" role="group" aria-label={t('search.filters')}>
        <SearchSuggestInput field="author" value={author} placeholder={t('search.author-placeholder')} onChange={setAuthor} />
        <SearchSuggestInput field="tags" value={tags} placeholder={t('search.tags-placeholder')} onChange={setTags} />
        <SearchSuggestInput field="category" value={category} placeholder={t('search.category-placeholder')} onChange={setCategory} />
        <div className="w-search-dates">
          <input
            className="w-search-filter w-search-date"
            type="date"
            aria-label={t('search.date-from')}
            aria-invalid={invalidDates}
            value={dateFrom}
            onChange={e => setDateFrom(e.target.value)}
          />
          <span className="w-search-date-sep">–</span>
          <input
            className="w-search-filter w-search-date"
            type="date"
            aria-label={t('search.date-to')}
            aria-invalid={invalidDates}
            value={dateTo}
            onChange={e => setDateTo(e.target.value)}
          />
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
                <a className="w-search-result-title" href={r.url}>
                  {highlightWords(r.title, r.words)}
                </a>
                <div className="w-search-result-excerpt">{highlightWords(r.excerpt, r.words)}</div>
                <div className="w-search-result-meta">
                  {r.author && (
                    <a className="w-search-result-author" href={r.author.url}>
                      {r.author.name}
                    </a>
                  )}
                  {r.createdAt && (
                    <span className="w-search-result-date" title={preciseTime(r.createdAt)}>
                      {t('search.created', { when: relTime(r.createdAt) })}
                    </span>
                  )}
                  {r.updatedAt && (
                    <span className="w-search-result-date" title={preciseTime(r.updatedAt)}>
                      {t('search.updated', { when: relTime(r.updatedAt) })}
                    </span>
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
