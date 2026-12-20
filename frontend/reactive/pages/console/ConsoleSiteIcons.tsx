import * as React from 'react'
import { SiteIcons, saveSiteIcon } from '~api/console-site'
import { t } from '~util/i18n'
import * as Styled from './Console.styles'

export default function ConsoleSiteIcons({ initial }: { initial: SiteIcons }) {
  const [icons, setIcons] = React.useState(initial)
  const [files, setFiles] = React.useState<Partial<Record<keyof SiteIcons, File>>>({})
  const [busy, setBusy] = React.useState(false)
  const [error, setError] = React.useState('')
  const [notice, setNotice] = React.useState('')
  const refs = [React.useRef<HTMLInputElement>(null), React.useRef<HTMLInputElement>(null)]
  const save = async (key: keyof SiteIcons, file: File | null, input: HTMLInputElement | null) => {
    if (busy) return
    setError('')
    setNotice('')
    setBusy(true)
    try {
      setIcons(await saveSiteIcon(key, file))
      if (input) input.value = ''
      setFiles(prev => ({ ...prev, [key]: undefined }))
      setNotice(t('console.icons.saved'))
    } catch (e) {
      setError(e instanceof Error ? e.message : t('console.site.save_failed'))
    } finally {
      setBusy(false)
    }
  }

  return (
    <Styled.SettingsSection disabled={busy}>
      <legend>{t('console.icons.title')}</legend>
      <Styled.Desc>{t('console.icons.formats')}</Styled.Desc>
      {(['icon', 'auth_icon'] as const).map((key, i) => (
        <Styled.Field key={key}>
          <Styled.Label htmlFor={'upload-' + key}>{t('console.icons.' + key)}</Styled.Label>
          {icons[key] && <img src={icons[key]} alt="" width={40} height={40} style={{ objectFit: 'contain' }} />}
          <Styled.Input
            type="file"
            id={'upload-' + key}
            ref={refs[i]}
            accept=".png,.jpg,.jpeg,.gif,.webp,.ico"
            onChange={e => setFiles(prev => ({ ...prev, [key]: e.target.files?.[0] }))}
          />
          <Styled.Button type="button" disabled={!files[key]} onClick={() => void save(key, files[key]!, refs[i].current)}>
            {t('console.icons.upload')}
          </Styled.Button>{' '}
          {icons[key] && (
            <Styled.Button type="button" onClick={() => void save(key, null, refs[i].current)}>
              {t('console.icons.clear')}
            </Styled.Button>
          )}
        </Styled.Field>
      ))}
      {error && (
        <Styled.Notice role="alert" $kind="error">
          {error}
        </Styled.Notice>
      )}
      {notice && (
        <Styled.Notice role="status" $kind="ok">
          {notice}
        </Styled.Notice>
      )}
    </Styled.SettingsSection>
  )
}
