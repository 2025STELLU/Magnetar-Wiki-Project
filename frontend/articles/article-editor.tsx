import { LocalEditor as Editor } from '../util/local-editor'
import { editor } from 'monaco-editor'
import * as React from 'react'
import { useEffect, useRef, useState } from 'react'
import styled from 'styled-components'
import { t } from '~util/i18n'
import { createArticle, fetchArticle, updateArticle } from '../api/articles'
import { makePreview } from '../api/preview'
import useConstCallback from '../util/const-callback'
import Loader from '../util/loader'
import { removeMessage, showPreviewMessage } from '../util/wikidot-message'
import WikidotModal from '../util/wikidot-modal'
import { Format, formats, formatSelection } from './markup'

interface Props {
  pageId: string
  pathParams?: { [key: string]: string }
  isNew?: boolean
  useAdvancedEditor?: boolean
  onClose?: () => void
  previewTitleElement?: HTMLElement | (() => HTMLElement)
  previewBodyElement?: HTMLElement | (() => HTMLElement)
  previewStyleElements?: () => HTMLStyleElement[]
}

function guessTitle(pageId: string) {
  const pageIdSplit = pageId.split(':', 2)
  if (pageIdSplit.length === 2) pageId = pageIdSplit[1]
  else pageId = pageIdSplit[0]

  let result = ''
  let brk = true
  for (let i = 0; i < pageId.length; i++) {
    let char = pageId[i]
    if (char === '-') {
      if (!brk) {
        result += ' '
      }
      brk = true
      continue
    }
    if (brk) {
      char = char.toUpperCase()
      brk = false
    } else {
      char = char.toLowerCase()
    }
    result += char
  }
  return result
}

function getElement(e?: HTMLElement | (() => HTMLElement | undefined)) {
  if (!e) {
    return undefined
  }
  if (typeof e === 'function') {
    return e()
  }
  return e
}

const Styles = styled.section`
  --paper: var(--mw-surface, #fff);
  --ink: var(--mw-text, #192740);
  --line: var(--mw-border, #d5dde9);
  --muted: var(--mw-muted, #52617b);
  --accent: var(--mw-accent, #3758c6);
  --soft: var(--mw-soft, #e8eeff);
  background: var(--paper);
  color: var(--ink);
  font: 15px/1.6 var(--mw-font, system-ui, sans-serif);
  text-align: start;
  border: 1px solid var(--line);
  border-radius: var(--mw-radius, 14px);
  margin: 1.25rem 0;
  padding: clamp(0.75rem, 3vw, 1.5rem);
  scroll-margin-top: 5rem;
  min-width: 0;

  .editor-heading,
  .editor-stats,
  .editor-actions,
  .editor-tools {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: 0.5rem;
  }

  .editor-heading,
  .editor-stats {
    justify-content: space-between;
  }
  .editor-heading {
    margin-bottom: 1rem;
  }
  .editor-toggle {
    color: var(--accent);
    background: transparent;
    border: 1px solid var(--line);
    border-radius: 7px;
    padding: 0.4rem 0.65rem;
    font: inherit;
    font-size: 14px;
    cursor: pointer;
  }
  .editor-heading h2 {
    color: var(--ink);
    font: inherit;
    font-weight: 700;
    font-size: 1.25rem;
    margin: 0;
    padding: 0;
    border: 0;
  }
  .editor-path {
    color: var(--muted);
    font:
      13px ui-monospace,
      monospace;
    overflow-wrap: anywhere;
  }
  .editor-stats {
    margin: 0.3rem 0 1rem;
    font-size: 13px;
    color: var(--muted);
    font-variant-numeric: tabular-nums;
  }
  .editor-area {
    position: relative;
  }
  .editor-area .loader {
    position: absolute;
    inset: 0 0 auto;
    color: var(--accent);
  }
  .editor-tools {
    padding: 0.4rem;
    gap: 0.2rem;
    border: 1px solid var(--line);
    border-bottom: 0;
    border-radius: 10px 10px 0 0;
    background: var(--mw-bg, #f4f6fa);
  }
  .editor-tools button,
  .editor-actions input {
    appearance: none;
    cursor: pointer;
    background: transparent;
    border: 1px solid transparent;
    border-radius: 7px;
    color: var(--ink);
    font: inherit;
    font-size: 14px;
    padding: 0.35rem 0.55rem;
    margin: 0;
    min-height: 36px;
    min-width: 36px;
    box-shadow: none;
  }
  .editor-tools button:hover:enabled,
  .editor-actions input:hover:enabled {
    background: var(--soft);
    color: var(--accent);
  }
  .editor-actions {
    margin-top: 1rem;
    justify-content: end;
  }
  .editor-actions input {
    padding: 0.5rem 1rem;
    border-color: var(--line);
  }
  #edit-cancel-button {
    margin-inline-end: auto;
  }
  #edit-save-button {
    font-weight: 700;
    color: var(--mw-accent-text, white);
    background: var(--accent);
    border-color: var(--accent);
  }
  #edit-save-button:hover:enabled {
    filter: brightness(0.93);
  }
  #edit-page-form :disabled {
    opacity: 0.6;
    cursor: not-allowed;
  }
  #edit-page-form label {
    display: block;
    margin: 0.65rem 0 0.3rem;
    color: var(--muted);
    font-size: 14px;
    font-weight: 600;
  }
  #edit-page-title,
  #edit-page-comments,
  #edit-page-textarea {
    display: block;
    width: 100%;
    min-width: 0;
    box-sizing: border-box;
    margin: 0;
    padding: 0.65rem 0.85rem;
    border: 1px solid var(--line);
    border-radius: 9px;
    color: var(--ink);
    background: var(--paper);
    font: inherit;
    font-size: 16px;
    resize: vertical;
  }
  #edit-page-textarea {
    min-height: 13rem;
    height: clamp(16rem, 44vh, 38rem);
    font: 16px/1.75 var(--wk-mono, ui-monospace, monospace);
    tab-size: 2;
    border-radius: 0 0 10px 10px;
  }
  #edit-page-form :is(input, textarea, button):focus-visible {
    outline: 2px solid var(--accent);
    outline-offset: 2px;
  }
  .advanced-editor.fullscreen {
    position: fixed;
    inset: 0;
    z-index: 5000;
    background: var(--paper);
  }
  @media (prefers-reduced-motion: no-preference) {
    @keyframes editor-enter {
      from {
        opacity: 0;
        transform: translateY(5px);
      }
      to {
        opacity: 1;
        transform: translateY(0);
      }
    }
    animation: editor-enter 0.18s ease-out;
    .editor-tools button,
    .editor-actions input {
      transition:
        background-color 0.15s,
        color 0.15s,
        transform 0.15s;
    }
    .editor-tools button:active:enabled,
    .editor-actions input:active:enabled {
      transform: translateY(1px);
    }
  }
  @media (prefers-reduced-motion: reduce) {
    .loader div {
      animation: none;
      left: 0;
      right: 0;
    }
  }
  @media (pointer: coarse) {
    .editor-tools button,
    .editor-actions input {
      min-height: 44px;
      min-width: 44px;
    }
  }
  @media (max-width: 440px) {
    .editor-actions input {
      flex: 1;
      padding: 0.45rem 0.35rem;
    }
  }
`

const ArticleEditor: React.FC<Props> = ({
  pageId,
  pathParams,
  isNew,
  useAdvancedEditor,
  onClose,
  previewTitleElement,
  previewBodyElement,
  previewStyleElements,
}) => {
  const [title, setTitle] = useState(() => (isNew ? guessTitle(pageId) : ''))
  const [source, setSource] = useState('')
  const [comment, setComment] = useState('')
  const [loading, setLoading] = useState(!isNew)
  const [saving, setSaving] = useState(false)
  const [savingSuccess, setSavingSuccess] = useState(false)
  const [error, setError] = useState('')
  const [fatalError, setFatalError] = useState(false)
  const [saved, setSaved] = useState(false)
  const [fullscreenEditor, setFullScreenEditor] = useState(false)
  const [previewOriginalTitle, setPreviewOriginalTitle] = useState<string>()
  const [previewOriginalTitleDisplay, setPreviewOriginalTitleDisplay] = useState<string>()
  const previewOriginalBody = useRef<Node[] | null>(null)
  const previewGeneration = useRef(0)
  const [previewing, setPreviewing] = useState(false)
  const [editorReady, setEditorReady] = useState(false)
  const [advanced, setAdvanced] = useState(!!useAdvancedEditor)
  const sourceRef = useRef<HTMLTextAreaElement>(null)
  const initial = useRef({ title, source: '' })
  const dirty = !saved && !loading && (title !== initial.current.title || source !== initial.current.source || !!comment)
  const locked = loading || saving || saved || fatalError
  const stats = React.useMemo(() => {
    let chars = 0
    let lines = 1
    for (const char of source) {
      chars++
      if (char === '\n') lines++
    }
    return { chars, lines }
  }, [source])
  const previewOriginalStyles = useRef<HTMLStyleElement[]>([])
  const previewStyles = useRef<HTMLStyleElement[]>([])

  const editorRef = useRef<editor.IStandaloneCodeEditor | null>(null)

  const monacoOptions: editor.IStandaloneEditorConstructionOptions = {
    wordWrap: 'on',
    readOnly: locked,
    ariaLabel: t('articles.editor.body'),
    minimap: { enabled: false },
  }

  useEffect(() => {
    setPreviewOriginalTitle(getElement(previewTitleElement)?.innerText)
    setPreviewOriginalTitleDisplay(getElement(previewTitleElement)?.style?.display)
    document.getElementById('edit-page-form')?.closest('section')?.scrollIntoView({ block: 'start' })
    previewOriginalStyles.current = previewStyleElements?.() ?? []

    window.addEventListener('beforeunload', handleRefresh)

    if (!isNew) {
      setLoading(true)
      fetchArticle(pageId)
        .then(data => {
          initial.current = { source: data.source ?? '', title: data.title ?? '' }
          setSource(data.source ?? '')
          setTitle(data.title ?? '')
        })
        .catch(e => {
          setFatalError(true)
          setError(e.error || t('common.server-unreachable'))
        })
        .finally(() => {
          setLoading(false)
        })
    }

    return () => {
      previewGeneration.current++
      window.removeEventListener('beforeunload', handleRefresh)
    }
  }, [])

  const handleRefresh = useConstCallback(event => {
    if (dirty) {
      event.preventDefault()
      event.returnValue = ''
    }
  })

  const onEditorDidMount = useConstCallback((editor, monaco) => {
    editorRef.current = editor
    setEditorReady(true)

    editor.addAction({
      id: 'toggle-fullscreen',
      label: t('articles.editor.fullscreen'),

      keybindings: [monaco.KeyCode.F11],

      precondition: null,
      keybindingContext: null,
      contextMenuGroupId: 'navigation',
      contextMenuOrder: 1.5,

      run: () => {
        setFullScreenEditor(prevFullScreenEditor => !prevFullScreenEditor)
      },
    })
  })

  const onSubmit = useConstCallback(() => {
    if (locked || previewing) return
    setSaving(true)
    setError('')
    setSavingSuccess(false)

    const input = {
      pageId: pageId,
      title: title,
      source: source,
      comment: comment,
      parent: pathParams?.['parent'],
    }

    if (isNew) {
      createArticle(input)
        .then(() => {
          setSavingSuccess(true)
          setSaved(true)
          setTimeout(() => {
            setSavingSuccess(false)
            window.location.href = `/${pageId}`
          }, 1000)
        })
        .catch(e => {
          setSaved(false)
          setFatalError(false)
          setError(e.error || t('common.server-unreachable'))
        })
        .finally(() => {
          setSaving(false)
        })
    } else {
      updateArticle(pageId, input)
        .then(() => {
          setSavingSuccess(true)
          setSaved(true)
          setTimeout(() => {
            setSavingSuccess(false)
            window.scrollTo(window.scrollX, 0)
            if (pathParams?.['edit']) {
              window.location.href = `/${pageId}`
            } else {
              window.location.reload()
            }
          }, 1000)
        })
        .catch(e => {
          setSavingSuccess(false)
          setFatalError(false)
          setSaved(false)
          setError(e.error || t('common.server-unreachable'))
        })
        .finally(() => {
          setSaving(false)
        })
    }
  })

  const dropPreviewStyles = () => {
    previewStyles.current.forEach(el => el.remove())
    previewStyles.current = []
  }

  const onPreview = useConstCallback(() => {
    if (locked || previewing) return
    setPreviewing(true)
    const generation = ++previewGeneration.current
    const data = {
      pageId: pageId,
      title: title,
      source: source,
      pathParams: pathParams,
    }

    makePreview(data)
      .then(function (resp) {
        if (generation !== previewGeneration.current) return
        showPreviewMessage()
        const titleEl = getElement(previewTitleElement)
        if (titleEl) {
          titleEl.innerText = resp.title
          titleEl.style.display = ''
        }
        const bodyEl = getElement(previewBodyElement)
        if (bodyEl) {
          if (!previewOriginalBody.current) previewOriginalBody.current = Array.from(bodyEl.childNodes)
          bodyEl.innerHTML = resp.content
        }
        if (previewStyleElements) {
          dropPreviewStyles()
          previewOriginalStyles.current.forEach(el => (el.disabled = true))
          previewStyles.current = (resp.styles ?? []).map(css => {
            const el = document.createElement('style')
            el.textContent = css
            document.head.appendChild(el)
            return el
          })
        }
      })
      .catch(e => {
        if (generation === previewGeneration.current) setError(e.error || t('common.server-unreachable'))
      })
      .finally(() => {
        if (generation === previewGeneration.current) setPreviewing(false)
      })
  })

  const onCancel = useConstCallback(e => {
    if (e) {
      e.preventDefault()
      e.stopPropagation()
    }
    if (dirty && !window.confirm(t('articles.editor.discard'))) return
    previewGeneration.current++
    removeMessage()
    const titleEl = getElement(previewTitleElement)
    if (typeof previewOriginalTitle === 'string' && titleEl) {
      titleEl.innerText = previewOriginalTitle
    }
    if (typeof previewOriginalTitleDisplay === 'string' && titleEl) {
      titleEl.style.display = previewOriginalTitleDisplay
    }
    const bodyEl = getElement(previewBodyElement)
    if (previewOriginalBody.current && bodyEl) {
      bodyEl.replaceChildren(...previewOriginalBody.current)
    }
    dropPreviewStyles()
    previewOriginalStyles.current.forEach(el => (el.disabled = false))
    if (onClose) onClose()
  })

  const onInputChange = useConstCallback(e => {
    const { name, value } = e.target
    if (name === 'title') {
      setTitle(value)
    } else if (name === 'comment') {
      setComment(value)
    }
  })

  const onSourceChange = useConstCallback((value: string) => {
    setSource(value || '')
  })

  const insertFormat = (kind: Format) => {
    if (locked) return
    const input = sourceRef.current
    const editor = editorRef.current
    const sample = t(kind === 'link' ? 'articles.editor.link-target' : 'articles.editor.placeholder')
    if (input) {
      const start = input.selectionStart
      const end = input.selectionEnd
      const { insert, anchor, head } = formatSelection(input.value, start, end, kind, sample)
      input.focus()
      // Prefer native insertion to preserve undo history. Non-supporting engines
      // still get a working selection through setRangeText.
      if (!document.execCommand?.('insertText', false, insert)) input.setRangeText(insert, start, end)
      setSource(input.value)
      input.setSelectionRange(anchor, head)
      return
    }

    const range = editor?.getSelection()
    const model = editor?.getModel()
    if (!editor || !model || !range) return
    const start = model.getOffsetAt(range.getStartPosition())
    const end = model.getOffsetAt(range.getEndPosition())
    const { insert, anchor, head } = formatSelection(model.getValue(), start, end, kind, sample)
    editor.focus()
    editor.pushUndoStop()
    editor.executeEdits('magnetar.format', [{ range, text: insert }])
    editor.pushUndoStop()
    const from = model.getPositionAt(anchor)
    const to = model.getPositionAt(head)
    editor.setSelection({ startLineNumber: from.lineNumber, startColumn: from.column, endLineNumber: to.lineNumber, endColumn: to.column })
  }

  const onShortcut = (event: React.KeyboardEvent<HTMLTextAreaElement>) => {
    if (!(event.metaKey || event.ctrlKey) || event.altKey || event.shiftKey || event.nativeEvent.isComposing) return
    const key = event.key.toLowerCase()
    if (key === 'b' || key === 'i') {
      event.preventDefault()
      insertFormat(key === 'b' ? 'bold' : 'italic')
    } else if (key === 'enter' && !previewing) {
      event.preventDefault()
      onPreview()
    }
  }

  const onCloseError = useConstCallback(() => {
    setError('')
    if (fatalError) {
      onCancel(null)
    }
  })

  return (
    <Styles aria-labelledby="edit-page-heading">
      {saving && (
        <WikidotModal isLoading>
          <p>{t('articles.editor.saving')}</p>
        </WikidotModal>
      )}
      {savingSuccess && (
        <WikidotModal>
          <p>{t('articles.editor.saved')}</p>
        </WikidotModal>
      )}
      {error && (
        <WikidotModal buttons={[{ title: t('articles.editor.error-dismiss'), onClick: onCloseError }]} isError>
          <p>
            <strong>{t('articles.editor.error-label')}</strong> {error}
          </p>
        </WikidotModal>
      )}
      <div className="editor-heading">
        <h2 id="edit-page-heading">{t(isNew ? 'articles.editor.title-new' : 'articles.editor.title-edit')}</h2>
        <span className="editor-path">/{pageId}</span>
        {useAdvancedEditor && (
          <button
            className="editor-toggle"
            type="button"
            disabled={locked}
            onClick={() => {
              setEditorReady(false)
              setAdvanced(!advanced)
              setFullScreenEditor(false)
              editorRef.current = null
            }}
          >
            {t(advanced ? 'articles.editor.use-basic' : 'articles.editor.use-advanced')}
          </button>
        )}
      </div>
      <form id="edit-page-form" onSubmit={e => e.preventDefault()} aria-busy={loading || saving}>
        <label htmlFor="edit-page-title">{t('articles.editor.page-title-label')}</label>
        <input id="edit-page-title" value={title} onChange={onInputChange} name="title" type="text" maxLength={128} disabled={locked} />
        <label htmlFor={advanced ? undefined : 'edit-page-textarea'}>{t('articles.editor.body')}</label>
        <div id="wd-editor-toolbar-panel" className="wd-editor-toolbar-panel" />
        <div className="editor-tools" role="group" aria-label={t('articles.editor.tools')}>
          {(Object.keys(formats) as Format[]).map(kind => (
            <button
              type="button"
              key={kind}
              data-markup={kind}
              disabled={locked || (advanced && !editorReady)}
              title={t('articles.editor.' + kind) + ' · ' + formats[kind].join('…')}
              onClick={() => insertFormat(kind)}
            >
              {kind === 'bold' ? (
                <b>{t('articles.editor.bold')}</b>
              ) : kind === 'italic' ? (
                <i>{t('articles.editor.italic')}</i>
              ) : kind === 'underline' ? (
                <u>{t('articles.editor.underline')}</u>
              ) : kind === 'strike' ? (
                <s>{t('articles.editor.strike')}</s>
              ) : (
                t('articles.editor.' + kind)
              )}
            </button>
          ))}
        </div>
        <div className="editor-area">
          {!advanced ? (
            <textarea
              id="edit-page-textarea"
              ref={sourceRef}
              value={source}
              onChange={e => onSourceChange(e.target.value)}
              onKeyDown={onShortcut}
              name="source"
              rows={20}
              disabled={locked}
              aria-describedby="edit-stats"
            />
          ) : (
            <div className={fullscreenEditor ? 'advanced-editor fullscreen' : 'advanced-editor'}>
              <Editor
                loading={t('articles.editor.loading')}
                height={fullscreenEditor ? '100%' : '350px'}
                value={source}
                onChange={onSourceChange}
                onMount={onEditorDidMount}
                options={monacoOptions}
              />
            </div>
          )}
          <div className="editor-stats" id="edit-stats">
            <span>{t('articles.editor.stats', stats)}</span>
            {!advanced && <span>{t('articles.editor.shortcuts')}</span>}
          </div>
          <label htmlFor="edit-page-comments">{t('articles.editor.comment-label')}</label>
          <textarea id="edit-page-comments" value={comment} onChange={onInputChange} name="comment" rows={2} disabled={locked} />
          {loading && <Loader className="loader" />}
        </div>
        <div className="editor-actions">
          <input
            id="edit-cancel-button"
            className="btn btn-danger"
            type="button"
            name="cancel"
            value={t('articles.editor.cancel')}
            onClick={onCancel}
            disabled={saving || saved}
          />
          <input
            id="edit-preview-button"
            className="btn btn-primary"
            type="button"
            name="preview"
            value={t(previewing ? 'articles.editor.previewing' : 'articles.editor.preview')}
            onClick={onPreview}
            disabled={locked || previewing}
          />
          <input
            id="edit-save-button"
            className="btn btn-primary"
            type="button"
            name="save"
            value={t('articles.editor.save')}
            onClick={onSubmit}
            disabled={locked || previewing}
          />
        </div>
      </form>
    </Styles>
  )
}

export default ArticleEditor
