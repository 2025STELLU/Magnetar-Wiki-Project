import { editor } from 'monaco-editor'
import * as React from 'react'
import { useEffect, useRef, useState } from 'react'
import styled from 'styled-components'
import { t } from '~util/i18n'
import { createArticle, fetchArticle, updateArticle } from '../api/articles'
import { makePreview } from '../api/preview'
import useConstCallback from '../util/const-callback'
import Loader from '../util/loader'
import { LocalEditor as Editor } from '../util/local-editor'
import { removeMessage, showPreviewMessage } from '../util/wikidot-message'
import WikidotModal from '../util/wikidot-modal'
import { EditorToolbar } from './editor-toolbar'
import { Format, formatSelection } from './markup'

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
  // The blog composer assigns a unique URL, not a proposed headline.
  if (/^blog:\d{4}-\d{2}-\d{2}-[0-9a-f]{12}$/.test(pageId)) return ''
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
  --editor-chrome: color-mix(in srgb, var(--accent) 4%, var(--paper));
  --editor-radius: clamp(3px, var(--mw-radius, 12px), 10px);
  --editor-inset: clamp(10px, 2vw, 22px);
  background: var(--paper);
  color: var(--ink);
  font: 15px/1.6 var(--mw-font, system-ui, sans-serif);
  text-align: start;
  border: 1px solid var(--line);
  border-radius: var(--mw-radius, 14px);
  box-shadow: 0 6px 20px rgb(12 26 53 / 4%);
  margin: 1.25rem 0;
  scroll-margin-top: 5rem;
  min-width: 0;

  .editor-heading,
  .editor-stats,
  .editor-actions {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: 6px 10px;
  }
  .editor-heading {
    padding: 12px var(--editor-inset);
    background: var(--editor-chrome);
    border-radius: var(--mw-radius, 14px) var(--mw-radius, 14px) 0 0;
    border-bottom: 1px solid var(--line);
  }
  .editor-heading h2 {
    display: flex;
    gap: 9px;
    align-items: center;
    color: var(--ink);
    font: inherit;
    font-weight: 700;
    font-size: 1.15rem;
    margin: 0;
    padding: 0;
    border: 0;
  }
  .editor-heading h2::before {
    content: '';
    width: 17px;
    height: 17px;
    background: var(--accent);
    clip-path: polygon(50% 0, 63% 37%, 100% 50%, 63% 63%, 50% 100%, 37% 63%, 0 50%, 37% 37%);
  }
  .editor-path {
    color: var(--muted);
    font: 13px/1.55 ui-monospace, monospace;
    margin-inline-end: auto;
    overflow-wrap: anywhere;
  }
  #edit-page-form {
    margin: 0;
    padding: 14px var(--editor-inset) var(--editor-inset);
  }
  .editor-stats {
    justify-content: space-between;
    margin: 0;
    padding: 7px 12px;
    font-size: 13px;
    line-height: 1.5;
    color: var(--muted);
    background: var(--editor-chrome);
    border: 1px solid var(--line);
    border-top: none;
    border-radius: 0 0 var(--editor-radius) var(--editor-radius);
    font-variant-numeric: tabular-nums;
    overflow-wrap: anywhere;
  }
  .editor-stats span:first-child {
    color: var(--ink);
    font-weight: 600;
  }
  .editor-area {
    position: relative;
  }
  .editor-area .loader {
    position: absolute;
    inset: 0 0 auto;
    color: var(--accent);
  }
  .editor-actions {
    margin-top: 16px;
    justify-content: flex-end;
  }
  .editor-toggle,
  .editor-actions input {
    appearance: none;
    cursor: pointer;
    background: var(--paper);
    border: 1px solid var(--line);
    border-radius: var(--editor-radius);
    color: var(--ink);
    font: 600 14px/1.5 var(--mw-font, system-ui, sans-serif);
    padding: 7px 18px;
    margin: 0;
    min-height: 38px;
    min-width: 44px;
    box-sizing: border-box;
    box-shadow: none;
  }
  .editor-toggle {
    padding-inline: 10px;
  }
  #edit-cancel-button {
    margin-inline-end: auto;
    border-color: transparent;
    color: var(--muted);
  }
  #edit-preview-button {
    background: var(--soft);
    color: var(--ink);
    border-color: color-mix(in srgb, var(--accent) 25%, var(--paper));
  }
  #edit-save-button {
    font-weight: 700;
    color: var(--mw-accent-text, white);
    background: var(--accent);
    border-color: var(--accent);
  }
  .editor-toggle:hover:enabled,
  #edit-cancel-button:hover:enabled,
  #edit-preview-button:hover:enabled {
    background: var(--editor-chrome);
    color: var(--ink);
    border-color: var(--accent);
  }
  #edit-save-button:hover:enabled {
    box-shadow: 0 3px 9px color-mix(in srgb, var(--accent) 24%, transparent);
  }
  #edit-page-form :disabled,
  .editor-toggle:disabled {
    opacity: 0.6;
    cursor: not-allowed;
  }
  #edit-page-form label {
    display: block;
    margin: 14px 0 5px;
    color: var(--ink);
    font-size: 14px;
    font-weight: 600;
  }
  #edit-page-form > label:first-child {
    margin-top: 0;
  }
  #edit-page-title,
  #edit-page-comments,
  #edit-page-textarea {
    display: block;
    width: 100%;
    min-width: 0;
    box-sizing: border-box;
    margin: 0;
    padding: 9px 12px;
    border: 1px solid var(--line);
    border-radius: var(--editor-radius);
    color: var(--ink);
    background: var(--paper);
    font: inherit;
    font-size: 16px;
    resize: vertical;
  }
  #edit-page-title {
    font-size: clamp(17px, 2vw, 20px);
    font-weight: 600;
    line-height: 1.4;
  }
  #edit-page-comments {
    line-height: 1.5;
  }
  #edit-page-textarea {
    padding: clamp(12px, 2vw, 20px);
    border-radius: 0;
  }
  #edit-page-textarea,
  .advanced-editor > textarea {
    min-height: 13rem;
    height: clamp(16rem, 44vh, 38rem);
    height: clamp(16rem, 44svh, 38rem);
    scroll-padding-block: 1.8em;
    font:
      400 16px/1.8 'Segoe UI',
      -apple-system,
      BlinkMacSystemFont,
      'PingFang SC',
      'Microsoft YaHei UI',
      'Microsoft YaHei',
      'Noto Sans CJK SC',
      system-ui,
      sans-serif;
    letter-spacing: normal;
    font-variant-ligatures: none;
    caret-color: var(--accent);
    scrollbar-color: var(--muted) transparent;
    scrollbar-width: thin;
    tab-size: 2;
  }
  .editor-toggle:focus-visible,
  #edit-page-form :is(#edit-page-title, #edit-page-comments, #edit-page-textarea, .editor-actions input, .editor-tools button):focus-visible {
    outline: 2px solid var(--accent);
    outline-offset: 2px;
  }
  #edit-page-form #edit-page-textarea:focus-visible {
    outline-offset: -2px;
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
    .editor-toggle,
    .editor-actions input {
      transition:
        border-color 0.15s,
        box-shadow 0.15s,
        background-color 0.15s,
        color 0.15s,
        transform 0.15s;
    }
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
  @media (any-pointer: coarse), (max-width: 520px) {
    .editor-toggle,
    .editor-actions input {
      min-height: 44px;
      min-width: 44px;
    }
  }
  @media (max-width: 440px) {
    --editor-inset: 8px;
    .editor-actions {
      gap: 5px;
    }
    .editor-stats {
      padding: 6px 9px;
      gap: 3px;
      font-size: 12px;
      text-wrap: balance;
    }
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
    fontFamily: '"Cascadia Mono", Consolas, "SFMono-Regular", "Microsoft YaHei UI", "PingFang SC", "Noto Sans CJK SC", monospace',
    fontSize: 15,
    lineHeight: 25,
    fontLigatures: false,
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

  const insertFormat = useConstCallback((kind: Format) => {
    if (locked) return
    const input = sourceRef.current
    const editor = editorRef.current
    const sample = t('articles.editor.placeholder')
    if (input) {
      const edit = formatSelection(input.value, input.selectionStart, input.selectionEnd, kind, sample)
      input.focus({ preventScroll: true })
      input.setSelectionRange(edit.start, edit.end)
      // Native insertion preserves the browser's undo stack.
      if (!document.execCommand?.('insertText', false, edit.insert)) input.setRangeText(edit.insert, edit.start, edit.end)
      setSource(input.value)
      input.setSelectionRange(edit.anchor, edit.head)
      return
    }

    const range = editor?.getSelection()
    const model = editor?.getModel()
    if (!editor || !model || !range) return
    const start = model.getOffsetAt(range.getStartPosition())
    const end = model.getOffsetAt(range.getEndPosition())
    const edit = formatSelection(model.getValue(), start, end, kind, sample)
    const span = (from: number, to: number) => {
      const a = model.getPositionAt(from)
      const b = model.getPositionAt(to)
      return { startLineNumber: a.lineNumber, startColumn: a.column, endLineNumber: b.lineNumber, endColumn: b.column }
    }
    editor.focus()
    editor.pushUndoStop()
    editor.executeEdits('magnetar.format', [{ range: span(edit.start, edit.end), text: edit.insert }])
    editor.pushUndoStop()
    editor.setSelection(span(edit.anchor, edit.head))
    editor.revealRangeInCenterIfOutsideViewport(span(edit.anchor, edit.head))
  })

  const onShortcut = (event: React.KeyboardEvent<HTMLTextAreaElement>) => {
    if (!(event.metaKey || event.ctrlKey) || event.altKey || event.shiftKey || event.nativeEvent.isComposing) return
    const key = event.key.toLowerCase()
    const shortcut = ({ b: 'bold', i: 'italic', u: 'underline', k: 'link' } as Record<string, Format>)[key]
    if (shortcut) {
      event.preventDefault()
      insertFormat(shortcut)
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
        <EditorToolbar disabled={locked || (advanced && !editorReady)} onInsert={insertFormat} />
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
                fallbackRef={sourceRef}
                onFallbackReady={() => setEditorReady(true)}
                onFallbackShortcut={onShortcut}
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
