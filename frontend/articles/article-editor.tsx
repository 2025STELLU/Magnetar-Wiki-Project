import { editor } from 'monaco-editor'
import * as React from 'react'
import { useEffect, useLayoutEffect, useRef, useState } from 'react'
import { createPortal } from 'react-dom'
import styled from 'styled-components'
import { t } from '~util/i18n'
import { createArticle, fetchArticle, updateArticle } from '../api/articles'
import { makePreview } from '../api/preview'
import useConstCallback from '../util/const-callback'
import Loader from '../util/loader'
import { LocalEditor as Editor } from '../util/local-editor'
import { EditorError, EditorErrorDialog, EditorPreviewNotice, EditorReceipt } from './editor-feedback'
import { articleDraftRecovery, canRestoreArticleDraft, loginDraftAccount, sameRecoveryDraft } from './draft-recovery'
import { EditorToolbar } from './editor-toolbar'
import { Format, formatSelection } from './markup'
import { canApplyStarter, needsStarterPreview, starterSource, starterTemplates } from './starter-template'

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

type Draft = { title: string; source: string }

function matchesDraft(first: Draft | null, second: Draft) {
  return first?.title === second.title && first?.source === second.source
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
    min-inline-size: 7.5rem;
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
  #edit-page-form :is(#edit-page-title, #edit-page-comments, #edit-page-textarea):focus {
    outline: none;
    border-color: color-mix(in srgb, var(--muted) 58%, var(--line));
  }
  .editor-toggle:focus-visible,
  &[data-keyboard-focus] #edit-page-form :is(#edit-page-title, #edit-page-comments, #edit-page-textarea):focus-visible,
  #edit-page-form :is(.editor-actions input, .editor-tools button, .editor-preview-state button):focus-visible {
    outline: 2px solid var(--accent);
    outline-offset: 2px;
  }
  &[data-keyboard-focus] #edit-page-form #edit-page-textarea:focus-visible {
    outline-offset: -2px;
  }
  @media (forced-colors: active) {
    #edit-page-form :is(#edit-page-title, #edit-page-comments, #edit-page-textarea):focus-visible {
      outline: 2px solid Highlight;
      outline-offset: -2px;
    }
  }
  .editor-preview-state {
    display: flex;
    flex-wrap: wrap;
    justify-content: flex-end;
    align-items: center;
    gap: 2px 12px;
    margin-block-start: 7px;
    color: var(--muted);
    font-size: 13px;
  }
  .editor-preview-state[data-stale='true'] {
    color: var(--ink);
    font-weight: 600;
  }
  .editor-preview-state button {
    min-block-size: 28px;
    padding: 2px 0;
    border: 0;
    background: transparent;
    color: var(--accent);
    cursor: pointer;
    font: 600 13px/1.4 var(--mw-font, system-ui, sans-serif);
  }
  .editor-preview-state button:hover { text-decoration: underline; }
  .editor-starter {
    margin-block: 0.75rem;
    border: 1px solid var(--line);
    border-radius: var(--editor-radius);
    background: var(--editor-chrome);
    color: var(--ink);
  }
  .editor-starter summary {
    box-sizing: border-box;
    min-block-size: 44px;
    padding: 10px 12px;
    cursor: pointer;
    font-weight: 600;
  }
  .editor-starter-options {
    display: grid;
    gap: 8px;
    padding: 0 12px 12px;
  }
  .editor-starter select {
    max-inline-size: 100%;
    min-block-size: 44px;
    padding: 4px 8px;
    color: var(--ink);
    background: var(--paper);
    border: 1px solid var(--line);
    border-radius: var(--editor-radius);
    font: inherit;
  }
  .editor-starter figure { margin: 0; }
  .editor-starter figcaption { color: var(--muted); font-size: 13px; }
  .editor-starter pre {
    margin: 0;
    padding: 8px 12px;
    border: 1px solid var(--line);
    background: var(--paper);
    color: var(--ink);
    white-space: pre-wrap;
    overflow-wrap: anywhere;
  }
  .editor-starter button,
  button.editor-starter-reset {
    justify-self: start;
    min-block-size: 44px;
  }
  .editor-starter :is(summary, select, button):focus-visible,
  button.editor-starter-reset:focus-visible {
    outline: 2px solid var(--accent);
    outline-offset: 2px;
  }
  .editor-recovery {
    margin-block: 0.75rem;
    padding: 8px 12px;
    border: 1px solid var(--line);
    border-radius: var(--editor-radius);
    color: var(--ink);
    background: var(--editor-chrome);
    font-size: 13px;
  }
  .editor-recovery p { margin: 0 0 4px; }
  .editor-recovery-actions { display: flex; flex-wrap: wrap; align-items: center; gap: 4px 8px; }
  .editor-recovery button { min-block-size: 44px; }
  .editor-recovery button:focus-visible { outline: 2px solid var(--accent); outline-offset: 2px; }
  .advanced-editor {
    border-inline: 1px solid var(--line);
    background: var(--paper);
  }
  .advanced-editor.fullscreen {
    border: 0;
    position: fixed;
    inset: 0;
    z-index: 5000;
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
  @media (any-pointer: coarse) {
    .editor-keyboard-help { display: none; }
    .editor-preview-state button { min-block-size: 44px; }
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
    .editor-actions input,
    #edit-preview-button {
      flex: 1;
      min-inline-size: 44px;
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
  const [draft, setDraft] = useState<Draft>(() => ({ title: isNew ? guessTitle(pageId) : '', source: '' }))
  const { title, source } = draft
  const currentDraft = useRef(draft)
  const initial = useRef(draft)
  const [comment, setComment] = useState('')
  const currentComment = useRef('')
  const recovery = useRef<ReturnType<typeof articleDraftRecovery> | null>(null)
  const recoveryScope = useRef<Parameters<typeof articleDraftRecovery>[1] | null>(null)
  const recoveryCheck = useRef<AbortController | null>(null)
  const [checkingRecovery, setCheckingRecovery] = useState(false)
  const [recoveryState, setRecoveryState] = useState<'off' | 'ready' | 'unavailable' | 'clear-failed' | 'restore-denied'>('off')
  const [recoveryOffered, setRecoveryOffered] = useState(false)
  const keepOffer = useRef(false)
  const restoredRecovery = useRef(false)
  const previewedRecovery = useRef<Draft | null>(null)
  const recoveryPublished = useRef(false)
  const [loading, setLoading] = useState(!isNew)
  const [saveStatus, setSaveStatus] = useState<'idle' | 'saving' | 'saved'>('idle')
  const saveRequest = useRef(false)
  const redirectTimer = useRef<number>()
  const [error, setError] = useState<EditorError | null>(null)
  const [fullscreenEditor, setFullScreenEditor] = useState(false)
  const [previewRequested, setPreviewRequested] = useState(false)
  const [previewDraft, setPreviewDraft] = useState<Draft | null>(null)
  const previewRequest = useRef<AbortController | null>(null)
  const [previewing, setPreviewing] = useState(false)
  const [starterID, setStarterID] = useState('')
  const insertedStarter = useRef<string | null>(null)
  const previewedStarter = useRef<Draft | null>(null)
  const starterNeedsPreview = needsStarterPreview(insertedStarter.current, draft, previewedStarter.current)
  const recoveryNeedsPreview = restoredRecovery.current && !matchesDraft(previewedRecovery.current, draft)
  const selectedStarter = starterSource(starterID, t)
  const previewStale = previewRequested && !matchesDraft(previewDraft, draft)
  const [editorReady, setEditorReady] = useState(false)
  const [advanced, setAdvanced] = useState(!!useAdvancedEditor)
  const editorSection = useRef<HTMLElement>(null)
  const sourceRef = useRef<HTMLTextAreaElement>(null)
  const editorRef = useRef<editor.IStandaloneCodeEditor | null>(null)
  const noticeRef = useRef<HTMLDivElement>(null)
  const actionTrigger = useRef<HTMLElement | null>(null)
  const mounted = useRef(false)
  const saving = saveStatus === 'saving'
  const saved = saveStatus === 'saved'
  const dirty = !saved && !loading && (!matchesDraft(initial.current, draft) || !!comment)
  const locked = loading || saveStatus !== 'idle' || error?.kind === 'load'
  const stats = React.useMemo(() => {
    let chars = 0
    let lines = 1
    for (const char of source) {
      chars++
      if (char === '\n') lines++
    }
    return { chars, lines }
  }, [source])
  const beforePreview = useRef<{
    title?: { element: HTMLElement; nodes: Node[]; display: string }
    content?: { element: HTMLElement; nodes: Node[] }
    styles: { element: HTMLStyleElement; disabled: boolean }[]
  } | null>(null)
  const previewStyles = useRef<HTMLStyleElement[]>([])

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
    mounted.current = true
    editorSection.current?.scrollIntoView({ block: 'start' })
    const section = editorSection.current
    const keyboard = (event: KeyboardEvent) => {
      if (event.key === 'Tab') section?.setAttribute('data-keyboard-focus', '')
    }
    const pointer = () => section?.removeAttribute('data-keyboard-focus')
    document.addEventListener('keydown', keyboard, true)
    document.addEventListener('pointerdown', pointer, true)
    window.addEventListener('beforeunload', handleRefresh)
    startRecovery()
    window.addEventListener('pagehide', flushRecovery)
    window.addEventListener('pageshow', onRecoveryPageShow)
    document.addEventListener('visibilitychange', onRecoveryVisibility)

    if (!isNew) {
      setLoading(true)
      fetchArticle(pageId)
        .then(data => {
          if (!mounted.current) return
          const next = { source: data.source ?? '', title: data.title ?? '' }
          initial.current = currentDraft.current = next
          setDraft(next)
        })
        .catch(e => {
          if (mounted.current) setError({ kind: 'load', message: e.error || t('common.server-unreachable') })
        })
        .finally(() => {
          if (mounted.current) setLoading(false)
        })
    }

    return () => {
      mounted.current = false
      recoveryCheck.current?.abort()
      discardPendingPreview()
      restoreArticle()
      window.clearTimeout(redirectTimer.current)
      document.removeEventListener('keydown', keyboard, true)
      document.removeEventListener('pointerdown', pointer, true)
      window.removeEventListener('beforeunload', handleRefresh)
      window.removeEventListener('pagehide', flushRecovery)
      window.removeEventListener('pageshow', onRecoveryPageShow)
      document.removeEventListener('visibilitychange', onRecoveryVisibility)
    }
  }, [])

  useEffect(() => {
    if (loading || saved || recoveryState === 'off' || !recovery.current || recoveryOffered) return
    const timer = window.setTimeout(flushRecovery, 400)
    return () => window.clearTimeout(timer)
  }, [draft, comment, loading, saved, recoveryOffered, recoveryState])

  useLayoutEffect(() => {
    if (!previewDraft) return
    const frame = window.requestAnimationFrame(() => {
      const el = noticeRef.current
      if (!el || !matchesDraft(previewDraft, currentDraft.current)) return
      el.focus({ preventScroll: true })
      el.scrollIntoView({ block: 'start' })
    })
    return () => window.cancelAnimationFrame(frame)
  }, [previewDraft])

  const handleRefresh = useConstCallback(event => {
    flushRecovery()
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

  const discardPendingPreview = () => {
    const request = previewRequest.current
    previewRequest.current = null
    request?.abort()
  }

  const dropPreviewStyles = () => {
    previewStyles.current.forEach(el => el.remove())
    previewStyles.current = []
  }

  const restoreArticle = () => {
    const before = beforePreview.current
    if (!before) return
    if (before.title) {
      before.title.element.replaceChildren(...before.title.nodes)
      before.title.element.style.display = before.title.display
    }
    if (before.content) before.content.element.replaceChildren(...before.content.nodes)
    dropPreviewStyles()
    before.styles.forEach(({ element, disabled }) => (element.disabled = disabled))
    beforePreview.current = null
  }

  const returnToEditor = useConstCallback(() => {
    const input = sourceRef.current
    if (input) {
      input.scrollIntoView({ block: 'center' })
      input.focus({ preventScroll: true })
    } else if (editorRef.current) {
      editorRef.current.getDomNode()?.scrollIntoView({ block: 'center' })
      editorRef.current.focus()
    } else {
      editorSection.current?.scrollIntoView({ block: 'start' })
      editorSection.current?.querySelector<HTMLInputElement>('#edit-page-title')?.focus({ preventScroll: true })
    }
  })

  const clearPreview = () => {
    discardPendingPreview()
    restoreArticle()
    setPreviewRequested(false)
    setPreviewDraft(null)
    setPreviewing(false)
  }

  const closePreview = useConstCallback((returnTo: 'editor' | 'save') => {
    clearPreview()
    if (returnTo === 'save') {
      window.requestAnimationFrame(() => document.getElementById('edit-save-button')?.focus({ preventScroll: true }))
    } else {
      returnToEditor()
    }
  })

  const setOffer = (present: boolean) => {
    keepOffer.current = present
    setRecoveryOffered(present)
  }

  const startRecovery = useConstCallback(() => {
    if (window.location.pathname.startsWith('/-/') || !getElement(previewBodyElement)?.isConnected) return
    const login = document.querySelector<HTMLElement>('#container > #header > #login-status[data-config]')
    const account = loginDraftAccount(login?.dataset.config)
    if (account === undefined) return
    try {
      const scope = { site: window.location.origin, account, page: pageId, creating: isNew === true }
      const store = articleDraftRecovery(window.sessionStorage, scope)
      const entry = store.read()
      recoveryScope.current = scope
      recovery.current = store
      setOffer(entry !== null)
      setRecoveryState('ready')
    } catch {
      setRecoveryState('unavailable')
    }
  })

  const recoveryDraft = () => ({ ...currentDraft.current, comment: currentComment.current })

  const flushRecovery = useConstCallback(() => {
    const store = recovery.current
    if (!store || keepOffer.current || loading || error?.kind === 'load' || recoveryPublished.current) return
    const draft = recoveryDraft()
    try {
      if (matchesDraft(initial.current, draft) && draft.comment === '') {
        store.clear()
        return
      }
      setRecoveryState(store.write(draft) ? 'ready' : 'unavailable')
    } catch {
      setRecoveryState('unavailable')
    }
  })

  const onRecoveryVisibility = useConstCallback(() => {
    if (document.visibilityState === 'hidden') flushRecovery()
  })

  const onRecoveryPageShow = useConstCallback((event: PageTransitionEvent) => {
    if (!event.persisted) return
    recoveryCheck.current?.abort()
    // A frozen page can return after an account switch. Do not use its old login projection.
    if (recovery.current) {
      recovery.current = null
      setOffer(false)
      setRecoveryState('off')
    }
    if (restoredRecovery.current) {
      restoredRecovery.current = false
      previewedRecovery.current = null
      currentComment.current = ''
      setComment('')
      changeDraft(initial.current)
      clearPreview()
    }
  })

  const restoreRecoveryDraft = useConstCallback(async () => {
    const store = recovery.current
    const scope = recoveryScope.current
    if (locked || previewRequest.current || saveRequest.current || recoveryCheck.current || !store || !scope ||
      !keepOffer.current || !getElement(previewBodyElement)?.isConnected) return
    const request = new AbortController()
    recoveryCheck.current = request
    setCheckingRecovery(true)
    const timer = window.setTimeout(() => request.abort(), 6000)
    try {
      // Another tab may have changed the cookie. Check current identity and permission
      // using a fresh same-site page, in inert markup, before displaying private text.
      const response = await fetch(window.location.pathname + window.location.search, {
        cache: 'no-store', credentials: 'same-origin', redirect: 'error',
        headers: { Accept: 'text/html' }, signal: request.signal,
      })
      if (response.status !== 200 && response.status !== 404 && response.status !== 403) throw new Error('draft access check')
      const template = document.createElement('template')
      template.innerHTML = await response.text()
      const login = template.content.querySelector<HTMLElement>('#container > #header > #login-status[data-config]')
      const options = template.content.querySelector<HTMLElement>('#main-content > #page-options-container[data-config]')
      if (!mounted.current || request.signal.aborted || recovery.current !== store ||
        previewRequest.current || saveRequest.current || recoveryPublished.current) return
      if (response.status !== (scope.creating ? 404 : 200) ||
        !canRestoreArticleDraft(login?.dataset.config, options?.dataset.config, scope)) {
        recovery.current = null
        setOffer(false)
        setRecoveryState('restore-denied')
        return
      }
      const current = recoveryDraft()
      if ((!matchesDraft(initial.current, current) || current.comment !== '') &&
        !window.confirm(t('articles.editor.recovery-replace'))) return
      const record = store.read()
      setOffer(false)
      if (!record) return
      if (sameRecoveryDraft(record.draft, current)) {
        store.clear(record.draft)
        return
      }
      clearPreview()
      insertedStarter.current = null
      previewedStarter.current = null
      restoredRecovery.current = true
      previewedRecovery.current = null
      changeDraft({ title: record.draft.title, source: record.draft.source })
      currentComment.current = record.draft.comment
      setComment(record.draft.comment)
      returnToEditor()
    } catch {
      if (mounted.current && recovery.current === store) setRecoveryState('restore-denied')
    } finally {
      window.clearTimeout(timer)
      if (recoveryCheck.current === request) {
        recoveryCheck.current = null
        if (mounted.current) setCheckingRecovery(false)
      }
    }
  })

  const discardRecoveryDraft = useConstCallback(() => {
    if (locked || !recovery.current || !keepOffer.current) return
    try {
      recovery.current.clear()
      setOffer(false)
    } catch {
      setRecoveryState('unavailable')
    }
  })

  const forgetRecoveryForEdit = useConstCallback(() => {
    const store = recovery.current
    recovery.current = null
    setOffer(false)
    try {
      store?.clear()
      setRecoveryState('off')
    } catch {
      setRecoveryState('clear-failed')
    }
  })

  const onSubmit = useConstCallback((trigger: HTMLElement) => {
    // Send exactly what was previewed. Deliberate saves that never opened a preview still work.
    const snapshot = currentDraft.current
    if (
      locked || saveRequest.current || previewRequest.current ||
      needsStarterPreview(insertedStarter.current, snapshot, previewedStarter.current) ||
      (restoredRecovery.current && !matchesDraft(previewedRecovery.current, snapshot)) ||
      (previewRequested && !matchesDraft(previewDraft, snapshot))
    ) return
    flushRecovery()
    const store = recovery.current
    saveRequest.current = true
    actionTrigger.current = trigger
    setSaveStatus('saving')
    setError(null)

    const submittedComment = currentComment.current
    const input = {
      pageId,
      ...snapshot,
      comment: submittedComment,
      parent: pathParams?.['parent'],
    }

    const saving = isNew ? createArticle(input) : updateArticle(pageId, input)
    saving.then(() => {
      recoveryPublished.current = true
      try { store?.clear({ ...snapshot, comment: submittedComment }) } catch { /* A stored backup must never block a confirmed save. */ }
      if (!mounted.current) return
      setSaveStatus('saved')
      redirectTimer.current = window.setTimeout(() => {
        if (isNew || pathParams?.['edit']) {
          window.location.href = `/${pageId}`
        } else {
          window.scrollTo(window.scrollX, 0)
          window.location.reload()
        }
      }, 1000)
    }).catch(e => {
      if (!mounted.current) return
      setSaveStatus('idle')
      setError({ kind: 'save', message: e.error || t('common.server-unreachable') })
    }).finally(() => {
      saveRequest.current = false
    })
  })

  const onPreview = useConstCallback((trigger: HTMLElement) => {
    if (locked || saveRequest.current || previewRequest.current) return
    const request = new AbortController()
    previewRequest.current = request
    actionTrigger.current = trigger
    setPreviewRequested(true)
    setPreviewing(true)
    setError(null)
    const snapshot = { ...currentDraft.current }

    makePreview({ pageId, ...snapshot, pathParams }, request.signal)
      .then(resp => {
        // A late response must not repaint the article or jump away from current typing.
        if (previewRequest.current !== request || !matchesDraft(snapshot, currentDraft.current)) return
        const titleEl = getElement(previewTitleElement)
        const bodyEl = getElement(previewBodyElement)
        if (!beforePreview.current) {
          beforePreview.current = {
            title: titleEl ? { element: titleEl, nodes: [...titleEl.childNodes], display: titleEl.style.display } : undefined,
            content: bodyEl ? { element: bodyEl, nodes: [...bodyEl.childNodes] } : undefined,
            styles: (previewStyleElements?.() ?? []).map(element => ({ element, disabled: element.disabled })),
          }
        }
        if (titleEl) {
          titleEl.textContent = resp.title
          titleEl.style.display = ''
        }
        if (bodyEl) bodyEl.innerHTML = resp.content
        if (previewStyleElements) {
          dropPreviewStyles()
          beforePreview.current.styles.forEach(({ element }) => (element.disabled = true))
          previewStyles.current = (resp.styles ?? []).map(css => {
            const el = document.createElement('style')
            el.textContent = css
            document.head.appendChild(el)
            return el
          })
        }
        if (insertedStarter.current !== null && bodyEl?.isConnected) previewedStarter.current = snapshot
        if (restoredRecovery.current && bodyEl?.isConnected) previewedRecovery.current = snapshot
        setPreviewDraft(snapshot)
      })
      .catch(e => {
        if (previewRequest.current === request) setError({ kind: 'preview', message: e.error || t('common.server-unreachable') })
      })
      .finally(() => {
        if (previewRequest.current === request) {
          previewRequest.current = null
          setPreviewing(false)
        }
      })
  })

  const onCancel = useConstCallback((event: React.MouseEvent | null) => {
    event?.preventDefault()
    event?.stopPropagation()
    if (dirty && !window.confirm(t('articles.editor.discard'))) return
    if (!keepOffer.current) {
      try { recovery.current?.clear() } catch { /* Storage must not block closing the editor. */ }
    }
    recovery.current = null
    discardPendingPreview()
    restoreArticle()
    onClose?.()
  })

  const changeDraft = useConstCallback((change: Partial<Draft>) => {
    const next = { ...currentDraft.current, ...change }
    if (matchesDraft(currentDraft.current, next)) return
    currentDraft.current = next
    setDraft(next)
    if (insertedStarter.current !== null && next.source === '') {
      insertedStarter.current = null
      previewedStarter.current = null
      clearPreview()
    } else if (previewRequest.current) {
      discardPendingPreview()
      setPreviewing(false)
    }
  })

  const onSourceChange = useConstCallback((value: string) => {
    changeDraft({ source: value || '' })
  })

  const applyStarter = useConstCallback((trigger: HTMLElement) => {
    if (
      locked || saveRequest.current || previewRequest.current ||
      !canApplyStarter(isNew === true, currentDraft.current) || !getElement(previewBodyElement)?.isConnected
    ) return
    const text = starterSource(starterID, t)
    if (!text) return
    insertedStarter.current = text
    previewedStarter.current = null
    changeDraft({ source: text })
    returnToEditor()
    onPreview(trigger)
  })

  const resetStarter = useConstCallback(() => {
    if (
      locked || saveRequest.current || previewRequest.current ||
      insertedStarter.current === null || insertedStarter.current !== currentDraft.current.source
    ) return
    changeDraft({ source: '' })
    returnToEditor()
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
      onSourceChange(input.value)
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
      onPreview(event.currentTarget)
    }
  }

  const onCloseError = useConstCallback(() => {
    const fatal = error?.kind === 'load'
    const trigger = actionTrigger.current
    setError(null)
    if (fatal) onCancel(null)
    window.requestAnimationFrame(() => {
      const target = fatal ? document.getElementById('edit-button') :
        trigger?.isConnected && !trigger.matches(':disabled') ? trigger : document.getElementById('edit-preview-button')
      target?.focus({ preventScroll: true })
    })
  })

  const previewNoticeTarget = document.getElementById('action-area-top')

  return (
    <Styles ref={editorSection} aria-labelledby="edit-page-heading">
      <EditorReceipt status={saveStatus} />
      {error && <EditorErrorDialog error={error} onDismiss={onCloseError} />}
      {previewDraft && previewNoticeTarget && createPortal(
        <EditorPreviewNotice noticeRef={noticeRef} stale={previewStale} onEditor={returnToEditor} onClose={() => closePreview('editor')} />,
        previewNoticeTarget,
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
        {recoveryState !== 'off' && !locked && (
          <section className="editor-recovery" aria-label={t('articles.editor.recovery-title')}>
            <p>{t(recoveryState === 'clear-failed' ? 'articles.editor.recovery-clear-failed' :
              recoveryState === 'restore-denied' ? 'articles.editor.recovery-denied' :
                recoveryState === 'unavailable' ? 'articles.editor.recovery-unavailable' :
              recoveryOffered ? 'articles.editor.recovery-offer' : 'articles.editor.recovery-private')}</p>
            <div className="editor-recovery-actions">
              {recoveryOffered && (
                <>
                  <button type="button" className="editor-toggle" onClick={restoreRecoveryDraft} disabled={previewing || checkingRecovery}>
                    {t(checkingRecovery ? 'articles.editor.recovery-checking' : 'articles.editor.recovery-restore')}
                  </button>
                  <button type="button" className="editor-toggle" onClick={discardRecoveryDraft} disabled={checkingRecovery}>
                    {t('articles.editor.recovery-discard')}
                  </button>
                </>
              )}
              {recovery.current && (
                <button type="button" className="editor-toggle" onClick={forgetRecoveryForEdit} disabled={checkingRecovery}>
                  {t('articles.editor.recovery-disable')}
                </button>
              )}
            </div>
          </section>
        )}
        <label htmlFor="edit-page-title">{t('articles.editor.page-title-label')}</label>
        <input id="edit-page-title" value={title} onChange={event => changeDraft({ title: event.target.value })} name="title" type="text" maxLength={128} disabled={locked} />
        {canApplyStarter(isNew === true, draft) && getElement(previewBodyElement)?.isConnected && (
          <details className="editor-starter">
            <summary>{t('articles.editor.starter-summary')}</summary>
            <div className="editor-starter-options">
              <label htmlFor="edit-page-starter">{t('articles.editor.starter-pick')}</label>
              <select id="edit-page-starter" value={starterID} onChange={event => setStarterID(event.target.value)} disabled={locked || previewing}>
                <option value="">{t('articles.editor.starter-empty')}</option>
                {starterTemplates.map(({ id }) => <option key={id} value={id}>{t('articles.editor.starter-' + id)}</option>)}
              </select>
              {selectedStarter && (
                <>
                  <figure>
                    <figcaption>{t('articles.editor.starter-source')}</figcaption>
                    <pre>{selectedStarter}</pre>
                  </figure>
                  <button type="button" className="editor-toggle" onClick={event => applyStarter(event.currentTarget)} disabled={locked || previewing}>
                    {t('articles.editor.starter-apply')}
                  </button>
                </>
              )}
            </div>
          </details>
        )}
        {insertedStarter.current === source && (
          <button type="button" className="editor-toggle editor-starter-reset" onClick={resetStarter} disabled={locked || previewing}>
            {t('articles.editor.starter-reset')}
          </button>
        )}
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
            {!advanced && <span className="editor-keyboard-help">{t('articles.editor.shortcuts')}</span>}
          </div>
          <label htmlFor="edit-page-comments">{t('articles.editor.comment-label')}</label>
          <textarea id="edit-page-comments" value={comment} onChange={event => {
            currentComment.current = event.target.value
            setComment(event.target.value)
          }} name="comment" rows={2} disabled={locked} />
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
            value={t(previewing ? 'articles.editor.previewing' : previewStale ? 'articles.editor.preview-refresh' : 'articles.editor.preview')}
            onClick={event => onPreview(event.currentTarget)}
            disabled={locked || previewing}
          />
          <input
            id="edit-save-button"
            className="btn btn-primary"
            type="button"
            name="save"
            value={t('articles.editor.save')}
            onClick={event => onSubmit(event.currentTarget)}
            disabled={locked || previewing || previewStale || starterNeedsPreview || recoveryNeedsPreview}
            aria-describedby={previewRequested ? 'editor-preview-status' :
              recoveryNeedsPreview ? 'editor-recovery-preview' : starterNeedsPreview ? 'editor-starter-status' : undefined}
          />
        </div>
        {recoveryNeedsPreview && !previewRequested && (
          <div id="editor-recovery-preview" className="editor-preview-state" role="status">{t('articles.editor.recovery-preview')}</div>
        )}
        {starterNeedsPreview && !previewRequested && (
          <div id="editor-starter-status" className="editor-preview-state" role="status">{t('articles.editor.starter-preview-required')}</div>
        )}
        {previewRequested && (
          <div className="editor-preview-state" data-stale={previewStale && !previewing}>
            <span id="editor-preview-status" role="status">
              {t(previewing ? 'articles.editor.previewing' : previewStale ? 'articles.editor.preview-refresh-required' : 'articles.editor.preview-current')}
            </span>
            <button type="button" onClick={() => closePreview('save')} disabled={locked}>{t('articles.editor.preview-close')}</button>
          </div>
        )}
      </form>
    </Styles>
  )
}

export default ArticleEditor
