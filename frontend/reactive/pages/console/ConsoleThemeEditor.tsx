import * as React from 'react'
import { Link, useNavigate } from 'react-router-dom'
import styled from 'styled-components'
import { ThemeDraft, deleteTheme, getThemeDraft, saveTheme } from '~api/console-themes'
import { t } from '~util/i18n'
import * as Styled from './Console.styles'

const CssInput = styled.textarea`
  width: 100%;
  resize: vertical;
  font-family: ui-monospace, monospace;
`

export default function ConsoleThemeEditor({ edit, preset }: { edit: string; preset: string | null }) {
  const navigate = useNavigate()
  const [draft, setDraft] = React.useState<ThemeDraft | null>(null)
  const [error, setError] = React.useState('')
  const [busy, setBusy] = React.useState(false)
  React.useEffect(() => {
    let live = true
    if (edit === 'new' && !preset) {
      setDraft({ id: 0, name: '', slug: '', css: '', external_url: '', mode: 'inline' })
    } else {
      getThemeDraft(edit === 'new' ? 'preset=' + encodeURIComponent(preset || '') : 'id=' + encodeURIComponent(edit))
        .then(row => {
          if (live) setDraft(row)
        })
        .catch(e => {
          if (live) setError(e.message || t('console.themes.load_failed'))
        })
    }
    return () => {
      live = false
    }
  }, [edit, preset])
  const apply = async (remove: boolean) => {
    if (!draft || busy || (remove && !window.confirm(t('console.theme_editor.confirm_delete', { name: draft.name })))) return
    setBusy(true)
    setError('')
    try {
      if (remove) await deleteTheme(draft.id)
      else await saveTheme(draft)
      navigate('/console/themes', { replace: true })
    } catch (e: any) {
      setError(e.message || t('console.theme_editor.write_failed'))
      setBusy(false)
    }
  }
  return (
    <section>
      <Link to="/console/themes">{t('console.themes.title')}</Link>
      <Styled.H1>{t(edit === 'new' ? 'console.themes.new' : 'console.themes.edit')}</Styled.H1>
      {error && <Styled.Notice $kind="error">{error}</Styled.Notice>}
      {!draft && !error && <Styled.Loading>{t('console.themes.loading')}</Styled.Loading>}
      {draft && (
        <form
          onSubmit={e => {
            e.preventDefault()
            void apply(false)
          }}
        >
          <fieldset disabled={busy}>
            <Styled.Field>
              <Styled.Label htmlFor="theme-edit-name">{t('console.theme_editor.name')}</Styled.Label>
              <Styled.Input id="theme-edit-name" required value={draft.name} onChange={e => setDraft({ ...draft, name: e.target.value })} />
            </Styled.Field>
            <Styled.Field>
              <Styled.Label htmlFor="theme-edit-slug">{t('console.theme_editor.slug')}</Styled.Label>
              <Styled.Input
                id="theme-edit-slug"
                required
                maxLength={220}
                pattern={String.raw`[a-zA-Z0-9_\-]+`}
                value={draft.slug}
                onChange={e => setDraft({ ...draft, slug: e.target.value })}
              />
            </Styled.Field>
            <Styled.Field>
              <Styled.Label htmlFor="theme-edit-mode">{t('console.theme_editor.mode')}</Styled.Label>
              <select id="theme-edit-mode" value={draft.mode} onChange={e => setDraft({ ...draft, mode: e.target.value as ThemeDraft['mode'] })}>
                <option value="inline">{t('console.theme_editor.inline')}</option>
                <option value="external">{t('console.theme_editor.external')}</option>
              </select>
            </Styled.Field>
            {draft.mode === 'inline' ? (
              <Styled.Field>
                <Styled.Label htmlFor="theme-edit-css">CSS</Styled.Label>
                <CssInput
                  id="theme-edit-css"
                  rows={18}
                  spellCheck={false}
                  value={draft.css}
                  onChange={e => setDraft({ ...draft, css: e.target.value })}
                />
              </Styled.Field>
            ) : (
              <Styled.Field>
                <Styled.Label htmlFor="theme-edit-url">{t('console.theme_editor.url')}</Styled.Label>
                <Styled.Input
                  id="theme-edit-url"
                  required
                  value={draft.external_url}
                  onChange={e => setDraft({ ...draft, external_url: e.target.value })}
                />
              </Styled.Field>
            )}
            <Styled.Button type="submit">{t('console.theme_editor.save')}</Styled.Button>{' '}
            {draft.id > 0 && (
              <Styled.Button type="button" onClick={() => void apply(true)}>
                {t('console.theme_editor.delete')}
              </Styled.Button>
            )}
          </fieldset>
        </form>
      )}
    </section>
  )
}
