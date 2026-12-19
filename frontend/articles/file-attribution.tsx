import * as React from 'react'
import type { FileAttribution } from '../api/files'
import { t } from '../util/i18n'

const licenses = ['CC0-1.0', 'CC-BY-4.0', 'CC-BY-SA-4.0', 'CC-BY-NC-SA-4.0'] as const

function validLink(value?: string): value is string {
  if (!value || new TextEncoder().encode(value).length > 800 || !value.startsWith('https://') ||
      /[\\\s\u0000-\u001f\u007f\uFFFD]/.test(value)) {
    return false
  }
  try {
    const u = new URL(value)
    return u.protocol === 'https:' && !u.username && !u.password && !u.port && u.hostname.includes('.')
  } catch {
    return false
  }
}

function knownLicense(code?: string): boolean {
  return licenses.some(l => l === code)
}

export function prepareFileAttribution(draft?: FileAttribution): { valid: boolean; data?: FileAttribution } {
  if (!draft) return { valid: true }
  const data: FileAttribution = {}
  for (const key of ['creator', 'source', 'sourceUrl', 'license', 'licenseUrl'] as const) {
    const value = draft[key]?.trim()
    if (value) data[key] = value
  }
  if (!Object.keys(data).length) return { valid: true }
  if ((data.sourceUrl && !validLink(data.sourceUrl)) ||
      (data.licenseUrl && !validLink(data.licenseUrl)) ||
      (data.license && data.license !== 'custom' && !knownLicense(data.license)) ||
      ((data.license === 'custom') !== !!data.licenseUrl)) {
    return { valid: false }
  }
  const json = JSON.stringify(data)
  if (new TextEncoder().encode(json).length > 2048 || encodeURIComponent(json).length > 4096) {
    return { valid: false }
  }
  return { valid: true, data }
}

interface FieldsProps {
  data?: FileAttribution
  disabled: boolean
  onChange: (value: FileAttribution) => void
}

export function AttributionFields({ data, disabled, onChange }: FieldsProps) {
  const change = (key: keyof FileAttribution, value: string) => {
    const next = { ...data, [key]: value }
    if (key === 'license' && value !== 'custom') {
      delete next.licenseUrl
    }
    onChange(next)
  }
  const field = (key: keyof FileAttribution, maxLength: number, type = 'text') => (
    <label>
      {t('articles.files.attribution-' + key)}
      <input
        type={type}
        maxLength={maxLength}
        value={data?.[key] || ''}
        onChange={e => change(key, e.target.value)}
      />
    </label>
  )
  return (
    <details>
      <summary>{t('articles.files.attribution-optional')}</summary>
      <fieldset className="w-attribution-fields" disabled={disabled}>
        <small>{t('articles.files.attribution-guidance')}</small>
        {field('creator', 160)}
        {field('source', 240)}
        {field('sourceUrl', 800, 'url')}
        <label>
          {t('articles.files.attribution-license')}
          <select value={data?.license || ''} onChange={e => change('license', e.target.value)}>
            <option value="">{t('articles.files.attribution-undeclared')}</option>
            {licenses.map(code => <option value={code} key={code}>{code}</option>)}
            <option value="custom">{t('articles.files.attribution-custom')}</option>
          </select>
        </label>
        {data?.license === 'custom' ? field('licenseUrl', 800, 'url') : null}
      </fieldset>
    </details>
  )
}

export function AttachmentAttribution({ data }: { data: FileAttribution }) {
  const source = validLink(data.sourceUrl) ? data.sourceUrl : undefined
  const terms = data.license === 'custom' && validLink(data.licenseUrl) ? data.licenseUrl : undefined
  const license = knownLicense(data.license) ? data.license : undefined
  if (!data.creator && !data.source && !source && !license && !terms) return null
  return (
    <small className="w-file-attribution">
      {data.creator ? <span>{t('articles.files.attribution-creator')}: {data.creator}<br /></span> : null}
      {data.source ? <span>{t('articles.files.attribution-source')}: {data.source}<br /></span> : null}
      {source ? <span><a href={source} target="_blank" rel="noopener noreferrer">{t('articles.files.attribution-sourceUrl')}</a><br /></span> : null}
      {license ? <span>{t('articles.files.attribution-license')}: {license}</span> : null}
      {terms ? <a href={terms} target="_blank" rel="noopener noreferrer">{t('articles.files.attribution-licenseUrl')}</a> : null}
    </small>
  )
}
