import * as React from 'react'
import { t } from '~util/i18n'
import Trans from '~util/trans'

interface Props {
  page_id?: string
  pageId?: string
  pathParams?: { [key: string]: string }
}

const Page404: React.FC<Props> = ({ page_id, pageId = page_id }) => (
  <section className="mw-create-page">
    <p id="404-message">
      <Trans id="page-404.not-found" children={{ page: <em>{pageId}</em> }} />
    </p>
    <div id="create-it-now-link">
      <a
        href={`/${pageId}/edit/true`}
        onClick={e => {
          if (!(window as any)._openNewEditor || e.metaKey || e.ctrlKey || e.shiftKey || e.altKey) return
          e.preventDefault()
          ;(window as any)._openNewEditor()
        }}
      >
        {t('page-404.create-page')}
      </a>
      <a href="/">{t('page-404.home')}</a>
    </div>
  </section>
)

export default Page404
