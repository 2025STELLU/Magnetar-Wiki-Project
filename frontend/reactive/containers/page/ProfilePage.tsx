import { t } from '~util/i18n'
import React from 'react'
import { ThemeProvider } from 'styled-components'
import { SYSTEM_THEME } from '~reactive/theme/Theme.consts'
import Navigation from './Navigation'
import Page from './Page'
import * as Styled from './Page.styles'

// Scope account colours to member routes; the console has its own palette.
const surface = 'var(--mw-surface, #fff)'
const accent = 'var(--mw-accent, #3758c6)'
const onAccent = 'var(--mw-accent-text, #fff)'
const line = 'var(--mw-border, #d5dde9)'
const memberTheme = {
  ...SYSTEM_THEME,
  primary: accent,
  primaryForeground: onAccent,
  pagePadding: surface,
  windowPadding: surface,
  windowStrong: line,
  windowBackground: 'var(--mw-bg, #f4f6fa)',
  foreground: 'var(--mw-text, #192740)',
  uiBackground: surface,
  uiForeground: 'var(--mw-muted, #52617b)',
  uiSelection: accent,
  uiSelectionForeground: onAccent,
  uiBorder: line,
  higlightBackground: 'var(--mw-soft, #e8eeff)',
  bar: accent,
  barForeground: onAccent,
  barMuted: onAccent,
  accent,
}

interface Props {
  crumb?: string
  children?: React.ReactNode
}

export const ProfilePage: React.FC<Props> = ({ children, crumb }) => {
  return (
    <ThemeProvider theme={memberTheme}>
      <Page title={t('page.profile-page.title')} crumb={crumb || t('page.profile-page.title')}>
        <Navigation />
        <Styled.MainContainer>{children}</Styled.MainContainer>
      </Page>
    </ThemeProvider>
  )
}

export default ProfilePage
