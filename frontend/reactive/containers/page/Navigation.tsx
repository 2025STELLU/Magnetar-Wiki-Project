import { t } from '~util/i18n'
import React from 'react'
import { useLocation } from 'react-router-dom'
import { Paths } from '~reactive/paths'
import { useConfigContext } from '~reactive/config'
import * as Styled from './Navigation.styles'

const Navigation: React.FC = () => {
  const { user } = useConfigContext()
  const { pathname } = useLocation()
  const strip = React.useRef<HTMLElement>(null)
  React.useLayoutEffect(() => {
    const nav = strip.current
    const active = nav?.querySelector<HTMLElement>('a[aria-current="page"]')
    if (!nav || !active) return
    // Keep the active link in the horizontal strip without scrolling the document.
    const reveal = () => {
      if (nav.scrollWidth <= nav.clientWidth) return
      const tab = active.getBoundingClientRect()
      const box = nav.getBoundingClientRect()
      if (tab.left < box.left || tab.right > box.right) {
        nav.scrollLeft += tab.left - box.left + (tab.width - box.width) / 2
      }
    }
    reveal()
    if (typeof ResizeObserver === 'undefined') return
    const observer = new ResizeObserver(reveal)
    observer.observe(nav)
    return () => observer.disconnect()
  }, [pathname])

  return (
    <Styled.Container ref={strip}>
      <Styled.ExternalLink href={`/-/users/${user.urlName || user.username}`}>{t('page.navigation.profile')}</Styled.ExternalLink>
      <Styled.ExternalLink href="/-/profile/edit">{t('page.navigation.edit-profile')}</Styled.ExternalLink>
      <Styled.Link to={Paths.notifications}>{t('page.navigation.notifications')}</Styled.Link>
      <Styled.Link to={Paths.messages}>{t('page.navigation.messages')}</Styled.Link>
      <Styled.Link to={Paths.favourites}>{t('page.navigation.favourites')}</Styled.Link>
      <Styled.Link to={Paths.ratings}>{t('page.navigation.ratings')}</Styled.Link>
      <Styled.Link to={Paths.likedPosts}>{t('page.navigation.liked-posts')}</Styled.Link>
      <Styled.Link to={Paths.myTickets}>{t('page.navigation.my-tickets')}</Styled.Link>
    </Styled.Container>
  )
}

export default Navigation
