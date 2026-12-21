import * as React from 'react'
import { SiteIcons, saveSiteIcon } from '~api/console-site'
import { t } from '~util/i18n'
import * as Styled from './Console.styles'
import * as Form from './ConsoleSiteControls.styles'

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
    <Form.Section id="site-icons" disabled={busy}>
      <legend>{t('console.icons.title')}</legend>
      <Styled.Desc id="site-icon-formats">{t('console.icons.formats')}</Styled.Desc>
      <Form.Pair>
        {(['icon', 'auth_icon'] as const).map((key, i) => (
          <Styled.Field key={key}>
            <Form.IconLabel htmlFor={'upload-' + key}>
              {icons[key] && <img src={icons[key]} alt="" width={28} height={28} />}
              {t('console.icons.' + key)}
            </Form.IconLabel>
            <Form.Controls>
              <Form.Picker
                type="file"
                id={'upload-' + key}
                ref={refs[i]}
                aria-describedby="site-icon-formats"
                accept=".png,.jpg,.jpeg,.gif,.webp,.ico,.svg,image/svg+xml"
                onChange={e => setFiles(prev => ({ ...prev, [key]: e.target.files?.[0] }))}
              />
              <Styled.Button type="button" disabled={!files[key]} onClick={() => void save(key, files[key]!, refs[i].current)}>
                {t('console.icons.upload')}
              </Styled.Button>
              {icons[key] && (
                <Styled.Button type="button" onClick={() => void save(key, null, refs[i].current)}>
                  {t('console.icons.clear')}
                </Styled.Button>
              )}
            </Form.Controls>
          </Styled.Field>
        ))}
      </Form.Pair>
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
    </Form.Section>
  )
}
