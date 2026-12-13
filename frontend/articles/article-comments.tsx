import React, { useEffect, useRef, useState } from 'react'
import { callModule } from '../api/modules'
import { language, t } from '../util/i18n'

interface Comment {
  id: number
  author: string
  createdAt: string
  title: string
  text: string
  url: string
  reply: boolean
}

interface Discussion {
  url: string
  count: number
  canPost: boolean
  locked: boolean
  guest: boolean
  posts: Comment[]
}

// Keep the draft and pending write outside the panel. Switching article tools
// must neither lose a reply nor allow a second submit before the first returns.
export function useArticleComments(pageId: string, active: boolean, initialCount: number, initialUrl?: string) {
  const [discussion, setDiscussion] = useState<Discussion>()
  const [draft, setDraft] = useState('')
  const [reply, setReply] = useState<Comment>()
  const [count, setCount] = useState(initialCount)
  const [url, setURL] = useState(initialUrl || '/forum/start')
  const [error, setError] = useState('')
  const [loading, setLoading] = useState(false)
  const [saving, setSaving] = useState(false)
  const [sent, setSent] = useState<number>()
  const [refresh, setRefresh] = useState(0)
  const writing = useRef(false)

  useEffect(() => {
    if (!active || writing.current) return
    let expired = false
    setLoading(true)
    setError('')
    callModule<Discussion>({ module: 'forumthread', method: 'comments', pageId })
      .then(data => {
        if (expired) return
        setDiscussion(data)
        setURL(data.url || initialUrl || '/forum/start')
        setCount(data.count)
      })
      .catch(err => {
        if (expired) return
        setDiscussion(undefined)
        setError(err.error || t('common.server-unreachable'))
      })
      .finally(() => {
        if (!expired) setLoading(false)
      })
    return () => { expired = true }
  }, [pageId, active, refresh, initialUrl])

  const reload = () => setRefresh(value => value + 1)
  const submit = async () => {
    const source = draft.trim()
    if (!source || !discussion?.canPost || writing.current || loading) return
    writing.current = true
    setSaving(true)
    setError('')
    setSent(undefined)
    try {
      const result = await callModule<{ postId: number }>({
        module: 'forumnewpost',
        method: 'comment',
        pageId,
        params: { source, replyto: reply?.id },
      })
      setDraft('')
      setReply(undefined)
      setCount(value => value + 1)
      setSent(result.postId)
      reload()
    } catch (err: any) {
      setError(err.error || t('common.server-unreachable'))
    } finally {
      writing.current = false
      setSaving(false)
    }
  }
  return { discussion, draft, setDraft, reply, setReply, url, count, loading, saving, error, sent, submit, reload }
}

interface Props {
  model: ReturnType<typeof useArticleComments>
  onClose: () => void
}

export default function ArticleComments({ model, onClose }: Props) {
  const { discussion, draft, setDraft, reply, setReply, url, count, loading, saving, error, sent, submit, reload } = model
  const textarea = useRef<HTMLTextAreaElement>(null)
  const target = (post?: Comment) => {
    setReply(post)
    textarea.current?.focus()
  }
  const shown = discussion?.posts.length || 0
  return (
    <section className="mw-comments" aria-labelledby="mw-comments-title">
      <button className="action-area-close btn btn-danger" type="button" onClick={onClose}>{t('articles.comments.close')}</button>
      <h1 id="mw-comments-title">{t('page-options.discuss')}</h1>
      <div className="mw-comments-bar">
        <span>{t(count > shown && shown > 0 ? 'articles.comments.recent' : 'articles.comments.count', { count, shown })}</span>
        <button type="button" onClick={reload} disabled={loading || saving}>{t('articles.comments.refresh')}</button>
        <a id="mw-comment-forum" href={url}>{t('articles.comments.forum')} <span aria-hidden="true">↗</span></a>
      </div>
      {error && <p role="alert">{error}</p>}
      {loading && <p role="status">{t('articles.comments.loading')}</p>}
      {discussion?.canPost ? (
        <form onSubmit={e => { e.preventDefault(); submit() }} aria-busy={saving}>
          {reply && (
            <div className="mw-comments-bar">
              <span>{t('articles.comments.reply-to', { author: reply.author })}</span>
              <button type="button" disabled={saving} onClick={() => target()}>{t('articles.comments.cancel')}</button>
            </div>
          )}
          <textarea
            ref={textarea}
            id="mw-comment-source"
            rows={3}
            aria-label={t('articles.comments.source')}
            placeholder={t('articles.comments.placeholder')}
            value={draft}
            readOnly={saving}
            onChange={e => setDraft(e.currentTarget.value)}
            onKeyDown={e => {
              if (e.key === 'Enter' && (e.ctrlKey || e.metaKey) && !e.nativeEvent.isComposing) {
                e.preventDefault()
                submit()
              }
            }}
          />
          <div className="mw-comments-bar">
            <span role="status">{sent && !draft && !reply ? t('articles.comments.sent') : 'Ctrl / ⌘ + Enter'}</span>
            <button id="mw-comment-submit" type="submit" disabled={!draft.trim() || saving || loading}>
              {t(saving ? 'articles.comments.sending' : reply ? 'articles.comments.submit-reply' : 'articles.comments.submit')}
            </button>
          </div>
        </form>
      ) : discussion && (
        <p className="mw-comment-note">
          {discussion.guest && !discussion.locked ? (
            <a href={`/-/login?to=${encodeURIComponent(window.location.href)}`}>{t('articles.comments.login')}</a>
          ) : t(discussion.locked ? 'articles.comments.locked' : 'articles.comments.readonly')}
        </p>
      )}
      {discussion && !shown && !loading && <p className="mw-comment-note">{t('articles.comments.empty')}</p>}
      {discussion?.posts.map(post => (
        <article className="mw-comment-post" data-post-id={post.id} data-new={sent === post.id} key={post.id}>
          <div className="mw-comments-bar">
            <strong>{post.author}</strong>
            {post.reply && <span>{t('articles.comments.reply')}</span>}
            <a href={post.url} title={t('articles.comments.open')}>
              <time dateTime={post.createdAt}>{new Date(post.createdAt).toLocaleString(language(), { dateStyle: 'medium', timeStyle: 'short' })}</time>
            </a>
            {discussion.canPost && (
              <button className="mw-comment-reply" type="button" disabled={saving} onClick={() => target(post)}>
                {t('articles.comments.reply')}
              </button>
            )}
          </div>
          {post.title && <strong>{post.title}</strong>}
          {post.text ? <p>{post.text}</p> : <a href={post.url}>{t('articles.comments.open')}</a>}
        </article>
      ))}
    </section>
  )
}
