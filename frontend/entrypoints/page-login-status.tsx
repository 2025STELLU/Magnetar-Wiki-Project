import { t } from '~util/i18n'
import * as React from 'react'
import { useEffect, useRef, useState } from 'react'
import CheckinButton from '~reactive/components/CheckinButton'
import { Paths } from '~reactive/paths'
import { UserData } from '../api/user'
import { DEFAULT_AVATAR, nameStyleProps } from '../util/user-view'

interface Props {
  user: UserData
  notificationCount: number
}

const PageLoginStatus: React.FC<Props> = ({ user, notificationCount }: Props) => {
  const [isOpen, setIsOpen] = useState(false)
  const menuRef = useRef<HTMLDivElement | null>(null)

  const triggerRef = useRef<HTMLButtonElement | null>(null)
  const [failedAvatar, setFailedAvatar] = useState('')
  const avatar = user.avatar && user.avatar !== failedAvatar ? user.avatar : DEFAULT_AVATAR

  useEffect(() => {
    if (!isOpen) return
    const onOutside = (e: Event) => {
      if (!(e.target instanceof Node)) return
      if (!menuRef.current?.contains(e.target) && !triggerRef.current?.contains(e.target)) setIsOpen(false)
    }
    const onKey = (e: KeyboardEvent) => {
      if (e.key !== 'Escape') return
      setIsOpen(false)
      triggerRef.current?.focus()
    }
    document.addEventListener('click', onOutside)
    document.addEventListener('focusin', onOutside)
    document.addEventListener('keydown', onKey)
    return () => {
      document.removeEventListener('click', onOutside)
      document.removeEventListener('focusin', onOutside)
      document.removeEventListener('keydown', onKey)
    }
  }, [isOpen])

  if (user.type === 'anonymous') {
    return (
      <>
        <a className="login-status-create-account btn" href="/-/signup">
          {t('page-login-status.sign-up')}
        </a>{' '}
        <span>{t('page-login-status.or')}</span>{' '}
        <a className="login-status-sign-in btn btn-primary" href={`/-/login?to=${encodeURIComponent(window.location.href)}`}>
          {t('page-login-status.sign-in')}
        </a>
      </>
    )
  } else {
    return (
      <>
        <span className="printuser w-user">
          <a className="w-user-link" aria-label={user.name || user.username} href={`/-/users/${user.urlName || user.username}`}>
            <img className="small" src={avatar} alt="" width={28} height={28}
              onError={() => { if (user.avatar && avatar !== DEFAULT_AVATAR) setFailedAvatar(user.avatar) }} />
            <span className="w-user-name" style={nameStyleProps(user.name_style)}>
              {user.name || user.username}
            </span>
          </a>
          <CheckinButton />
        </span>
        {(user.admin || user.staff) && (
          <>
            {' '}|{' '}
            <a id="w-admin-link" href="/-/console/">
              {t('console.title')}
            </a>
          </>
        )}
        {notificationCount > 0 && (
          <>
            {' '}
            <a href={`/-${Paths.notificationsUnread}`}>
              <strong>({notificationCount})</strong>
            </a>
          </>
        )}
        <span className="mw-account-actions">
          <a id="my-account" href={`/-/users/${user.urlName || user.username}`}>{t('page-login-status.profile')}</a>
          <button id="account-topbutton" type="button" ref={triggerRef} onClick={() => setIsOpen(open => !open)}
            aria-expanded={isOpen} aria-controls={isOpen ? 'account-options' : undefined}>
            {t('page-login-status.more')}
          </button>
        </span>
        {isOpen && (
          <div id="account-options" ref={menuRef} style={{ display: 'block' }}>
            <ul>
              {(user.admin || user.staff) && (
                <li><a href="/-/console">{t('page-login-status.admin')}</a></li>
              )}
              <li>
                <a href={`/-/notifications`}>{t('page-login-status.notifications')}</a>
              </li>
              <li>
                <a href={`/-/messages`}>{t('page-login-status.messages')}</a>
              </li>
              <li>
                <a href={`/-/favourites`}>{t('page-login-status.favourites')}</a>
              </li>
              <li>
                <a href={`/-/ratings`}>{t('page-login-status.ratings')}</a>
              </li>
              <li>
                <a href={`/-/liked-posts`}>{t('page-login-status.liked-posts')}</a>
              </li>
              <li>
                <a href={`/-/my-tickets`}>{t('page-login-status.my-tickets')}</a>
              </li>
              <li>
                <a href={`/-/profile/edit`}>{t('page-login-status.settings')}</a>
              </li>
              <li>
                <a href={`/-/logout?to=${encodeURIComponent(window.location.href)}`}>{t('page-login-status.sign-out')}</a>
              </li>
            </ul>
          </div>
        )}
      </>
    )
  }
}

export default PageLoginStatus
