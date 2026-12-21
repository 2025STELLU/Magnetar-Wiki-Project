import { Editor, EditorProps, loader } from '@monaco-editor/react'
import React, { useEffect, useState } from 'react'
import styled, { keyframes } from 'styled-components'
import { t } from './i18n'

let pending: Promise<void> | undefined

// These are separate, same-origin build outputs, not part of the reader JS.
// Avoid the React wrapper's default CDN loader even if our local assets fail.
async function loadCore() {
  const moduleURL = '/-/static/mw-monaco.js'
  const style = document.createElement('link')
  style.rel = 'stylesheet'
  style.href = '/-/static/mw-monaco.css'
  const css = new Promise<void>((resolve, reject) => {
    style.onload = () => resolve()
    style.onerror = reject
    document.head.appendChild(style)
  })
  Object.assign(window, {
    MonacoEnvironment: {
      getWorker: () => new Worker('/-/static/mw-monaco-worker.js', { type: 'module', name: 'mw-editor' }),
    },
  })
  const [monaco] = await Promise.all([import(moduleURL), css])
  if (!monaco?.editor?.create) throw new Error('Invalid local editor module')
  loader.config({ monaco })
}

const drift = keyframes`
  50% { transform: translateY(-2px); }
`

const ellipsis = keyframes`
  from { clip-path: inset(0 100% 0 0); }
  to { clip-path: inset(0); }
`

const Surface = styled.div`
  position: relative;
  min-inline-size: 0;
`

const Loading = styled.div`
  position: absolute;
  inset: 0;
  display: grid;
  place-items: center;
  box-sizing: border-box;
  padding: 12px;
  background: var(--paper, var(--mw-surface, #fff));
  color: var(--muted, var(--mw-muted, #52617b));
  text-align: center;
  pointer-events: none;

  .mw-editor-loading-dots {
    display: inline-block;
    inline-size: 3ch;
    white-space: nowrap;
    font-family: monospace;
  }

  @media (prefers-reduced-motion: no-preference) {
    .mw-editor-loading-label { animation: ${drift} 1.5s ease-in-out infinite; }
    .mw-editor-loading-dots { animation: ${ellipsis} 1.5s steps(3, jump-start) infinite; }
  }
`

interface Props extends Omit<EditorProps, 'loading' | 'onChange'> {
  loading: string
  onChange: (value: string) => void
  fallbackRef?: React.RefObject<HTMLTextAreaElement>
  onFallbackReady?: () => void
  onFallbackShortcut?: React.KeyboardEventHandler<HTMLTextAreaElement>
}

export const LocalEditor: React.FC<Props> = ({ loading, onChange, onMount, fallbackRef, onFallbackReady, onFallbackShortcut, ...props }) => {
  const [state, setState] = useState<'loading' | 'ready' | 'failed'>('loading')
  const [mounted, setMounted] = useState(false)
  useEffect(() => {
    let active = true
    pending ??= loadCore()
    pending.then(
      () => active && setState('ready'),
      () => active && setState('failed'),
    )
    return () => {
      active = false
    }
  }, [])
  useEffect(() => {
    if (state === 'failed') onFallbackReady?.()
  }, [state, onFallbackReady])
  if (state === 'failed')
    return (
      <>
        <div role="status">{t('articles.editor.fallback')}</div>
        <textarea
          ref={fallbackRef}
          onKeyDown={onFallbackShortcut}
          className={props.className}
          style={{ width: '100%', boxSizing: 'border-box', height: props.height }}
          value={props.value}
          aria-label={props.options?.ariaLabel}
          disabled={props.options?.readOnly}
          onChange={event => onChange(event.target.value)}
        />
      </>
    )
  return (
    <Surface style={{ height: props.height ?? '100%', width: props.width ?? '100%' }}>
      {state === 'ready' && (
        <Editor
          {...props}
          height="100%"
          width="100%"
          loading={null}
          onChange={value => onChange(value ?? '')}
          onMount={(instance, monaco) => {
            onMount?.(instance, monaco)
            setMounted(true)
          }}
        />
      )}
      {!mounted && (
        <Loading className="mw-editor-loading" role="status">
          <span className="mw-editor-loading-label">
            {loading.replace(/(?:\.{3}|…)\s*$/u, '')}
            <span className="mw-editor-loading-dots" aria-hidden="true">...</span>
          </span>
        </Loading>
      )}
    </Surface>
  )
}
