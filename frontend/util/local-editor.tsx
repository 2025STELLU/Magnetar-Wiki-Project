import { Editor, EditorProps, loader } from '@monaco-editor/react'
import React, { useEffect, useState } from 'react'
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

interface Props extends Omit<EditorProps, 'onChange'> {
  onChange: (value: string) => void
  fallbackRef?: React.RefObject<HTMLTextAreaElement>
  onFallbackReady?: () => void
  onFallbackShortcut?: React.KeyboardEventHandler<HTMLTextAreaElement>
}

export const LocalEditor: React.FC<Props> = ({ onChange, fallbackRef, onFallbackReady, onFallbackShortcut, ...props }) => {
  const [state, setState] = useState<'loading' | 'ready' | 'failed'>('loading')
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
  if (state === 'loading') return <div role="status">{props.loading}</div>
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
  return <Editor {...props} onChange={value => onChange(value ?? '')} />
}
