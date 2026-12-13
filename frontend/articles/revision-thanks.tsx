import * as React from 'react'
import { useEffect, useRef, useState } from 'react'
import { ArticleLogEntry, thankRevision } from '~api/articles'
import { t } from '~util/i18n'

// Keep the confirmation tied to a stable revision, not its current row number.
export const RevisionThanks: React.FC<{ pageId: string; entry: ArticleLogEntry }> = ({ pageId, entry }) => {
  const [confirming, setConfirming] = useState(false)
  const [sending, setSending] = useState(false)
  const [sent, setSent] = useState(false)
  const [error, setError] = useState('')
  const dialog = useRef<HTMLDialogElement>(null)
  const thanked = sent || entry.thanks?.sent
  const revisionId = entry.thanks?.revisionId

  useEffect(() => {
    if (confirming) dialog.current?.showModal()
  }, [confirming])

  if (!revisionId) return null

  const send = async () => {
    if (sending || thanked) return
    setSending(true)
    setError('')
    try {
      await thankRevision(pageId, revisionId)
      setSent(true)
      dialog.current?.close()
    } catch (e) {
      setError(e.error || t('common.server-unreachable'))
    } finally {
      setSending(false)
    }
  }

  const label = t('articles.history.thanks-title', { name: entry.user.name, revision: entry.revNumber })
  return (
    <>
      <button
        className="mw-revision-thanks"
        type="button"
        aria-haspopup="dialog"
        aria-disabled={!!thanked}
        aria-live="polite"
        title={thanked ? t('articles.history.thanks-sent') : label}
        onClick={() => {
          if (thanked) return
          setError('')
          setConfirming(true)
        }}
      >
        <svg width="14" height="14" viewBox="0 0 24 24" stroke="currentColor" strokeWidth="2" strokeLinejoin="round"
          fill={thanked ? 'currentColor' : 'none'} aria-hidden="true">
          <path d="M12 21 3.6 12.6a5.65 5.65 0 0 1 8-8l.4.4.4-.4a5.65 5.65 0 1 1 8 8Z" />
        </svg>
        {t(thanked ? 'articles.history.thanks-sent' : 'articles.history.thanks')}
      </button>
      {confirming && (
        <dialog
          className="mw-thanks-dialog"
          ref={dialog}
          aria-labelledby="mw-thanks-title"
          aria-describedby="mw-thanks-note"
          onCancel={e => { if (sending) e.preventDefault() }}
          onClose={() => setConfirming(false)}
        >
          <strong id="mw-thanks-title">{label}</strong>
          <p id="mw-thanks-note">{t('articles.history.thanks-note')}</p>
          {error && <p role="alert">{error}</p>}
          <div className="buttons">
            <button type="button" className="btn" disabled={sending} onClick={() => dialog.current?.close()}>
              {t('articles.history.thanks-cancel')}
            </button>
            <button type="button" data-send-thanks className="btn btn-primary" disabled={sending} onClick={send}>
              {t(sending ? 'articles.history.thanks-sending' : 'articles.history.thanks-send')}
            </button>
          </div>
        </dialog>
      )}
    </>
  )
}
