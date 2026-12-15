import { useEffect, useRef, useState } from 'react'
import { deleteArticleVotes } from '../api/articles'
import { fetchPageVotes, ModuleRateVote, ratePage, RatingMode } from '../api/rate'
import useConstCallback from '../util/const-callback'
import { t } from '../util/i18n'
import { syncInlineRatings } from './rate-inline-sync'

export interface RatingTotals {
  mode: RatingMode
  rating: number
  voteCount: number
  popularity: number
}

interface RatingSnapshot extends RatingTotals {
  ownVote: number | null
  votes?: ModuleRateVote[]
}

// The dock owns this snapshot so the total and pending write survive panel changes.
export function usePageRating(pageId: string, active: boolean, initial: RatingTotals, canRate: boolean, canReset: boolean) {
  const [snapshot, setSnapshot] = useState<RatingSnapshot>(() => ({ ...initial, ownVote: null }))
  const [failure, setFailure] = useState<{ kind: 'read' | 'write'; message: string }>()
  const [loading, setLoading] = useState(false)
  const [saving, setSaving] = useState(false)
  const read = useRef<AbortController | null>(null)
  const writing = useRef(false)
  const needsRead = useRef(false)

  const accept = (next: RatingSnapshot) => {
    setSnapshot(next)
    syncInlineRatings(pageId, next)
  }

  const load = useConstCallback(async () => {
    if (writing.current) {
      needsRead.current = true
      return
    }
    read.current?.abort()
    const request = new AbortController()
    read.current = request
    setLoading(true)
    setFailure(previous => previous?.kind === 'read' ? undefined : previous)
    try {
      const result = await fetchPageVotes(pageId, request.signal)
      if (!request.signal.aborted) accept(result)
    } catch (e) {
      if (!request.signal.aborted) {
        const message = e.error || t('common.server-unreachable')
        setFailure(previous => previous?.kind === 'write' ? previous : { kind: 'read', message })
      }
    } finally {
      if (!request.signal.aborted) setLoading(false)
      if (read.current === request) read.current = null
    }
  })

  useEffect(() => {
    if (active) void load()
  }, [active, load])

  useEffect(() => {
    if (initial.mode === 'disabled') return
    const inlineUpdated = (event: MessageEvent) => {
      if (event.source === window && event.origin === window.location.origin &&
          event.data?.type === 'rate_updated' && event.data?.pageId === pageId) void load()
    }
    window.addEventListener('message', inlineUpdated)
    return () => {
      window.removeEventListener('message', inlineUpdated)
      read.current?.abort()
    }
  }, [pageId, initial.mode, load])

  const save = useConstCallback(async (value: number | null, reset = false) => {
    if (writing.current || snapshot.mode === 'disabled' || !(reset ? canReset : canRate)) return
    writing.current = true
    read.current?.abort()
    setLoading(false)
    setSaving(true)
    setFailure(undefined)
    let committed = false
    try {
      if (reset) {
        // DELETE returns an acknowledgement, not article votes.
        await deleteArticleVotes(pageId)
        accept({ mode: snapshot.mode, rating: 0, voteCount: 0, popularity: 0, ownVote: null })
      } else {
        const { rating, voteCount, popularity, ratingMode } = await ratePage({ pageId, value })
        accept({ mode: ratingMode, rating, voteCount, popularity, ownVote: value })
      }
      committed = true
    } catch (e) {
      setFailure({ kind: 'write', message: e.error || t('common.server-unreachable') })
    } finally {
      writing.current = false
      setSaving(false)
      if (committed || needsRead.current) {
        needsRead.current = false
        void load()
      }
    }
  })

  const reload = () => {
    setFailure(undefined)
    void load()
  }

  return { snapshot, failure, loading, saving, save, reload }
}
