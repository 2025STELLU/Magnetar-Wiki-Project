import { t } from '~util/i18n'
import React from 'react'
import { useConfigContext } from '~reactive/config'
import * as Styled from './Header.styles'

interface Props {
  crumb: string
}

const Header: React.FC<Props> = ({ crumb }) => {
  const { site } = useConfigContext()
  return (
    <Styled.Container>
      <Styled.Brand href="/">
        {site?.systemIcon ? <Styled.BrandLogo src={site.systemIcon} alt="" /> : (
          <svg aria-hidden="true" width="26" height="26" viewBox="0 0 40 40" fill="none">
            <ellipse cx="20" cy="20" rx="18" ry="8" transform="rotate(-30 20 20)" stroke="currentColor" strokeWidth="1.7" />
            <path d="M20 2C22 16 24 18 34 20C24 22 22 24 20 38C18 24 16 22 6 20C16 18 18 16 20 2Z" fill="currentColor" />
          </svg>
        )}
        <Styled.Wordmark>MagnetarWiki</Styled.Wordmark>
      </Styled.Brand>
      <Styled.Divider />
      <Styled.Path>
        <b>{crumb}</b>
      </Styled.Path>
      <Styled.Spacer />
      <Styled.GoHome href="/">{t('page.header.back-to-site')}</Styled.GoHome>
    </Styled.Container>
  )
}

export default Header
