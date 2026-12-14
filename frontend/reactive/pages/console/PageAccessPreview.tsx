import * as React from 'react'
import { PageAccess, PagePermissions, previewPageAccess } from '~api/console-pages'
import { APIError } from '~util/fetch-util'
import { t } from '~util/i18n'
import * as Styled from './Console.styles'
import * as A from './PagePermissions.styles'

const actions = ['read', 'edit', 'manage'] as const

const PageAccessPreview: React.FC<{ page: PagePermissions }> = ({ page }) => {
  const [target, setTarget] = React.useState<'self' | 'guest' | number>('self')
  const [result, setResult] = React.useState<PageAccess>()
  const [pending, setPending] = React.useState(false)
  const [error, setError] = React.useState('')
  const current = React.useRef<AbortController>()
  React.useEffect(() => () => current.current?.abort(), [])

  // Submit only the index of a saved rule bound to this revision. No member
  // directory, free-text username field or unsaved ACL data is involved.
  const members = React.useMemo(() => {
    const options = new Map<number, { index: number; name: string }>()
    if (page.can_preview_members) {
      page.rules.forEach((rule, index) => {
        if (rule.role_id == null && rule.user_id && rule.username && !options.has(rule.user_id)) {
          options.set(rule.user_id, { index, name: rule.username })
        }
      })
    }
    return Array.from(options.values())
  }, [page])

  const clear = () => {
    current.current?.abort()
    setPending(false)
    setResult(undefined)
    setError('')
  }
  const check = async () => {
    clear()
    const controller = new AbortController()
    current.current = controller
    setPending(true)
    try {
      const data = await previewPageAccess(page, target, controller.signal)
      if (!controller.signal.aborted) setResult(data)
    } catch (err) {
      if (controller.signal.aborted) return
      const status = err instanceof APIError ? err.status : 0
      setError(
        t(
          status === 409 || status === 404
            ? 'console.preview.stale'
            : status === 403 || status === 401
              ? 'console.preview.forbidden'
              : 'console.preview.failed',
        ),
      )
    } finally {
      if (!controller.signal.aborted) setPending(false)
    }
  }

  return (
    <A.Preview aria-labelledby="acl-preview-title">
      <A.Row>
        <strong id="acl-preview-title">{t('console.preview.title')}</strong>
        <Styled.Input
          as="select"
          id="acl-preview-subject"
          value={target}
          aria-label={t('console.preview.target')}
          onChange={e => {
            clear()
            const v = e.target.value
            setTarget(v === 'self' || v === 'guest' ? v : Number(v))
          }}
        >
          <option value="self">{t('console.preview.self')}</option>
          <option value="guest">{t('console.preview.guest')}</option>
          {members.map(({ index, name }) => (
            <option key={index} value={index}>
              @{name}
            </option>
          ))}
        </Styled.Input>
        <A.Choice type="button" id="acl-preview-check" disabled={pending} onClick={check}>
          {t(pending ? 'console.preview.checking' : 'console.preview.check')}
        </A.Choice>
      </A.Row>
      <p>{t('console.preview.scope')}</p>
      <div role="status" aria-atomic="true" aria-busy={pending}>
        {error && <p>{error}</p>}
        {result && (
          <dl>
            {actions.map(action => {
              const { allowed, reason, role_id } = result[action]
              const role = page.roles.find(r => r.id === role_id)
              const builtin = role && (role.slug === 'everyone' || role.slug === 'registered') && role.name === role.slug
              const label = builtin ? t('console.preview.' + role.slug) : role?.name || role?.slug || ''
              const source = role_id != null && !role ? 'inherited' : reason
              return (
                <div key={action} data-access={action}>
                  <dt>{t('console.preview.' + action)}</dt>
                  <dd>
                    <b data-allowed={allowed}>{t(allowed ? 'console.preview.granted' : 'console.preview.denied')}</b>
                    <span>{t('console.preview.' + source, { role: label })}</span>
                  </dd>
                </div>
              )
            })}
          </dl>
        )}
      </div>
    </A.Preview>
  )
}

export default PageAccessPreview
