import { t } from '~util/i18n'
import * as React from 'react'
import { useState } from 'react'
import { changeWorks } from '../api/works'
import useConstCallback from '../util/const-callback'

export const DOCK_PARTS = ['edit', 'rating', 'favourite', 'tags', 'comments', 'history', 'files', 'more'] as const

interface Props {
  articleId: number
  hidden: string[]
  onSaved: (hidden: string[]) => void
  onClose?: () => void
}

// Superusers choose, per page, which parts of the bottom bar readers see.
const ArticleDock: React.FC<Props> = ({ articleId, hidden, onSaved, onClose }) => {
  const [off, setOff] = useState(() => new Set(hidden))
  const [saving, setSaving] = useState(false)
  const [error, setError] = useState('')

  const toggle = (part: string) => {
    setOff(prev => {
      const next = new Set(prev)
      if (next.has(part)) next.delete(part)
      else next.add(part)
      return next
    })
  }

  const onCancel = useConstCallback((e?: React.SyntheticEvent) => {
    e?.preventDefault()
    onClose?.()
  })

  const onSave = useConstCallback(async (e: React.FormEvent) => {
    e.preventDefault()
    const list = ['all', ...DOCK_PARTS].filter(p => off.has(p))
    setSaving(true)
    setError('')
    try {
      await changeWorks({ action: 'setPageDock', articleId, hidden: list })
      onSaved(list)
      onClose?.()
    } catch (err: any) {
      setError(err?.error || t('common.server-unreachable'))
    } finally {
      setSaving(false)
    }
  })

  const all = off.has('all')
  return (
    <form className="mw-dock-settings" onSubmit={onSave}>
      <a className="action-area-close btn btn-danger" href="#" onClick={onCancel}>
        {t('page-options.dock.close')}
      </a>
      <h1>{t('page-options.dock.title')}</h1>
      <p className="mw-dock-settings-help">{t('page-options.dock.help')}</p>
      <label className="mw-dock-settings-all">
        <input type="checkbox" checked={all} onChange={() => toggle('all')} />
        {t('page-options.dock.all')}
      </label>
      <fieldset disabled={all} className="mw-dock-settings-parts">
        <legend>{t('page-options.dock.parts')}</legend>
        {DOCK_PARTS.map(part => (
          <label key={part}>
            <input type="checkbox" checked={off.has(part)} onChange={() => toggle(part)} />
            {t(`page-options.dock.part.${part}`)}
          </label>
        ))}
      </fieldset>
      {error && <p className="mw-dock-settings-error" role="alert">{error}</p>}
      <div className="buttons form-actions">
        <button type="button" className="btn btn-default" onClick={onCancel}>{t('page-options.dock.cancel')}</button>
        <button type="submit" className="btn btn-primary" disabled={saving}>{t('page-options.dock.save')}</button>
      </div>
    </form>
  )
}

export default ArticleDock
