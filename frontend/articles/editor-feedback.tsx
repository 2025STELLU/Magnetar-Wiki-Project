import React, { useLayoutEffect, useRef } from 'react'
import styled from 'styled-components'
import { t } from '~util/i18n'

type IconName = 'saving' | 'saved' | 'error'

const Mark = ({ name }: { name: IconName }) => (
  <svg aria-hidden="true" viewBox="0 0 20 20" width="18" height="18" fill="none" stroke="currentColor" strokeWidth="1.9" strokeLinecap="round" strokeLinejoin="round">
    {name === 'saving' && <path d="M10 3a7 7 0 1 1-5.7 2.9" />}
    {name === 'saved' && <path d="m4.5 10 3.7 3.7 7.5-7.5" />}
    {name === 'error' && <path d="M10 5v5.5m0 3.5h.01" />}
  </svg>
)

const Receipt = styled.div`
  position: fixed;
  z-index: 70;
  inset-inline: 0;
  inset-block-end: max(1rem, env(safe-area-inset-bottom, 0px));
  margin-inline: auto;
  inline-size: min(19rem, calc(100% - 24px));
  pointer-events: none;

  .editor-receipt {
    --receipt-mark: var(--mw-accent, #3758c6);
    box-sizing: border-box;
    display: flex;
    align-items: center;
    min-block-size: 52px;
    gap: 10px;
    padding: 8px 12px;
    color: var(--mw-text, #192740);
    background: var(--mw-surface, #fff);
    border: 1px solid var(--mw-border, #d5dde9);
    border-radius: var(--mw-radius, 12px);
    box-shadow: var(--mw-shadow, 0 8px 22px rgb(12 26 53 / 13%));
    font: 600 14px/1.5 var(--mw-font, system-ui, sans-serif);
  }
  .editor-receipt[data-state='saved'] {
    --receipt-mark: color-mix(in srgb, var(--mw-text, #192740) 43%, #168973);
  }
  .editor-receipt-mark {
    display: grid;
    place-items: center;
    flex: none;
    inline-size: 30px;
    block-size: 30px;
    color: var(--receipt-mark);
    background: color-mix(in srgb, var(--receipt-mark) 12%, var(--mw-surface, #fff));
    border-radius: 50%;
  }

  @media (prefers-reduced-motion: no-preference) {
    @keyframes editor-receipt-enter {
      from { opacity: 0; transform: translateY(6px); }
      to { opacity: 1; transform: translateY(0); }
    }
    @keyframes editor-receipt-spin { to { transform: rotate(1turn); } }
    @keyframes editor-receipt-check {
      from { opacity: 0.4; transform: scale(.74); }
      to { opacity: 1; transform: scale(1); }
    }
    .editor-receipt {
      animation: editor-receipt-enter 160ms ease-out;
    }
    .editor-receipt[data-state='saving'] svg {
      animation: editor-receipt-spin 850ms linear infinite;
    }
    .editor-receipt[data-state='saved'] svg {
      animation: editor-receipt-check 160ms ease-out;
    }
  }
`

export const EditorReceipt = ({ status }: { status: 'idle' | 'saving' | 'saved' }) => (
  <Receipt role="status" aria-live="polite" aria-atomic="true">
    {status !== 'idle' && (
      <div className="editor-receipt" data-state={status}>
        <span className="editor-receipt-mark"><Mark key={status} name={status} /></span>
        {t('articles.editor.' + status)}
      </div>
    )}
  </Receipt>
)

const ErrorWindow = styled.dialog`
  --error-mark: color-mix(in srgb, var(--mw-text, #192740) 28%, #b53c4f);
  box-sizing: border-box;
  inline-size: min(25rem, calc(100% - 24px));
  max-block-size: calc(100% - 24px);
  padding: 0;
  color: var(--mw-text, #192740);
  background: var(--mw-surface, #fff);
  border: 1px solid var(--mw-border, #d5dde9);
  border-radius: var(--mw-radius, 12px);
  box-shadow: 0 18px 44px rgb(12 26 53 / 19%);
  font: 14px/1.55 var(--mw-font, system-ui, sans-serif);

  &::backdrop { background: rgb(16 24 40 / 45%); }
  .editor-error-head {
    display: flex;
    align-items: flex-start;
    gap: 10px;
    padding: 14px 14px 8px;
  }
  .editor-error-mark {
    display: grid;
    place-items: center;
    flex: none;
    inline-size: 32px;
    block-size: 32px;
    color: var(--error-mark);
    background: color-mix(in srgb, var(--error-mark) 12%, var(--mw-surface, #fff));
    border-radius: 8px;
  }
  h2 {
    margin: 0 0 2px;
    color: inherit;
    font: 700 16px/1.45 var(--mw-font, system-ui, sans-serif);
  }
  p {
    margin: 0;
    overflow-wrap: anywhere;
    color: var(--mw-muted, #52617b);
  }
  .editor-error-actions {
    display: flex;
    justify-content: flex-end;
    padding: 8px 14px 14px;
  }
  button {
    appearance: none;
    min-inline-size: 44px;
    min-block-size: 44px;
    padding: 5px 12px;
    border: 1px solid var(--mw-border, #d5dde9);
    border-radius: 7px;
    cursor: pointer;
    color: inherit;
    background: var(--mw-bg, #f6f7f9);
    font: 600 14px/1.45 var(--mw-font, system-ui, sans-serif);
  }
  button:hover { background: var(--mw-soft, #e8eeff); }
  button:focus-visible {
    outline: 2px solid var(--mw-accent, #3758c6);
    outline-offset: 2px;
  }
  @media (prefers-reduced-motion: no-preference) {
    @keyframes editor-error-enter {
      from { opacity: 0; transform: translateY(5px); }
      to { opacity: 1; transform: translateY(0); }
    }
    &[open] { animation: editor-error-enter 150ms ease-out; }
  }
`

export type EditorError = { kind: 'load' | 'preview' | 'save'; message: string }

export function EditorErrorDialog({ error, onDismiss }: { error: EditorError; onDismiss: () => void }) {
  const dialog = useRef<HTMLDialogElement>(null)
  const close = useRef<HTMLButtonElement>(null)
  useLayoutEffect(() => {
    const el = dialog.current
    el?.showModal()
    close.current?.focus({ preventScroll: true })
    return () => {
      if (el?.open) el.close()
    }
  }, [])

  return (
    <ErrorWindow
      ref={dialog}
      className="editor-error"
      role="alertdialog"
      aria-labelledby="editor-error-title"
      aria-describedby="editor-error-detail"
      onCancel={event => { event.preventDefault(); onDismiss() }}
      onKeyDown={event => {
        // This modal has one action. Keep Tab here instead of reaching the browser chrome.
        if (event.key === 'Tab') { event.preventDefault(); close.current?.focus({ preventScroll: true }) }
      }}
    >
      <div className="editor-error-head">
        <span className="editor-error-mark"><Mark name="error" /></span>
        <div>
          <h2 id="editor-error-title">{t('articles.editor.error-' + error.kind)}</h2>
          <p id="editor-error-detail">{error.message}</p>
        </div>
      </div>
      <div className="editor-error-actions">
        <button type="button" ref={close} onClick={onDismiss}>{t(error.kind === 'load' ? 'articles.editor.error-dismiss' : 'articles.editor.return-to-editing')}</button>
      </div>
    </ErrorWindow>
  )
}

const PreviewNotice = styled.div`
  margin-block-end: 1rem;
  padding: .64rem .85rem;
  border: 1px solid var(--mw-border, #d5dde9);
  border-inline-start: 3px solid var(--mw-accent, #3758c6);
  border-radius: var(--mw-radius, 12px);
  color: var(--mw-text, #192740);
  background: var(--mw-soft, #e8eeff);
  font: 14px/1.55 var(--mw-font, system-ui, sans-serif);
  scroll-margin-block-start: 16px;

  &[data-stale='true'] {
    border-inline-start-color: var(--mw-muted, #52617b);
    background: var(--mw-bg, #f6f7f9);
  }
  strong { display: block; }
  p { margin: 2px 0; }
  .editor-preview-buttons { display: flex; flex-wrap: wrap; gap: 4px 12px; }
  button {
    padding: 3px 0;
    border: 0;
    background: transparent;
    cursor: pointer;
    color: var(--mw-accent, #3758c6);
    font: 600 13px/1.5 var(--mw-font, system-ui, sans-serif);
  }
  button:hover { text-decoration: underline; }
  @media (any-pointer: coarse) { button { min-block-size: 44px; } }
`

export function EditorPreviewNotice({ noticeRef, stale, onEditor, onClose }: {
  noticeRef: React.Ref<HTMLDivElement>
  stale: boolean
  onEditor: () => void
  onClose: () => void
}) {
  return (
    <PreviewNotice ref={noticeRef} className="editor-preview-notice" data-stale={stale} role="region" aria-labelledby="editor-preview-title" tabIndex={-1}>
      <strong id="editor-preview-title">{t(stale ? 'articles.editor.preview-stale-title' : 'articles.editor.preview-title')}</strong>
      <p>{t(stale ? 'articles.editor.preview-refresh-required' : 'articles.editor.preview-explanation')}</p>
      <div className="editor-preview-buttons">
        <button type="button" onClick={onEditor}>{t('articles.editor.return-to-editing')}</button>
        <button type="button" onClick={onClose}>{t('articles.editor.preview-close')}</button>
      </div>
    </PreviewNotice>
  )
}
