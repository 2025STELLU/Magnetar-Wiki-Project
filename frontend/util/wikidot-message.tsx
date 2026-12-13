import React from 'react'
import styled from 'styled-components'
import { t } from '~util/i18n'
import { renderTo, unmountFromRoot } from '~util/react-render-into'
import { UserData } from '../api/user'
import useConstCallback from './const-callback'
import formatDate from './date-format'
import UserView from './user-view'

interface Button {
  title: string
  onClick: () => void
}

interface Props {
  buttons?: Array<Button>
  background?: string
  children?: React.ReactNode
}

const Styles = styled.div`
  .w-message {
    padding: 0.7rem 1rem;
    border-radius: var(--mw-radius, 14px);
    border: 1px solid var(--mw-border, #d5dde9);
    border-inline-start: 4px solid var(--mw-accent, #3758c6);
    margin-bottom: 1rem;
    color: var(--mw-text, #192740);
    background: var(--mw-soft, #e8eeff);
    line-height: 1.65;
    button {
      background: transparent;
      color: var(--mw-accent, #3758c6);
      font: inherit;
      font-weight: 600;
      padding: 0.25rem 0;
      cursor: pointer;
      border: none;
    }
    button:hover {
      text-decoration: underline;
    }
  }
`

const WikidotMessage: React.FC<Props> = ({ children, buttons, background }: Props) => {
  const handleCallback = useConstCallback((e, callback) => {
    e.preventDefault()
    e.stopPropagation()
    callback()
  })

  return (
    <Styles>
      <div className="w-message" role="status" style={{ background }}>
        {children}
        {buttons && <br />}
        {buttons?.map((button, i) => (
          <React.Fragment key={i}>
            <button type="button" onClick={e => handleCallback(e, button.onClick)}>
              {button.title}
            </button>
            {i !== buttons.length - 1 && ' | '}
          </React.Fragment>
        ))}
      </div>
    </Styles>
  )
}

function getMessageContainer() {
  return document.getElementById('action-area-top')!
}

function addMessage(message: React.ReactNode) {
  renderTo(getMessageContainer(), message)
}

export function removeMessage() {
  const node = getMessageContainer()
  unmountFromRoot(node)
}

export function showPreviewMessage() {
  const onDown = () => {
    setTimeout(() => {
      const editor = document.getElementById('edit-page-form')
      if (editor) {
        editor.scrollIntoView({ block: 'center' })
        document.getElementById('edit-page-textarea')?.focus({ preventScroll: true })
      } else window.scrollTo(window.scrollX, document.body.scrollHeight)
    }, 1)
  }

  const onClose = () => {
    removeMessage()
  }

  const message = (
    <WikidotMessage
      buttons={[
        { title: t('util.wikidot-message.to-editor'), onClick: onDown },
        { title: t('util.wikidot-message.dismiss'), onClick: onClose },
      ]}
    >
      {t('util.wikidot-message.preview-note')}
      <br />
      {t('util.wikidot-message.unsaved-note')}
    </WikidotMessage>
  )

  addMessage(message)
  setTimeout(() => {
    getMessageContainer()?.scrollIntoView({ block: 'start' })
  }, 1)
}

export function showVersionMessage(num: number, date: Date, user: UserData, pageId: string) {
  const onDown = () => {
    setTimeout(() => {
      window.scrollTo(window.scrollX, document.body.scrollHeight)
    }, 1)
  }

  const onClose = () => {
    removeMessage()
  }

  const message = (
    <WikidotMessage
      buttons={[
        { title: t('util.wikidot-message.to-revisions'), onClick: onDown },
        { title: t('util.wikidot-message.dismiss'), onClick: onClose },
      ]}
    >
      <table>
        <tbody>
          <tr>
            <td>{t('util.wikidot-message.revision-label')}</td>
            <td>{num}</td>
          </tr>
          <tr>
            <td>{t('util.wikidot-message.date-label')}</td>
            <td>{formatDate(date)}</td>
          </tr>
          <tr>
            <td>{t('util.wikidot-message.author-label')}</td>
            <td>
              <UserView data={user} />
            </td>
          </tr>
          <tr>
            <td>{t('util.wikidot-message.page-label')}</td>
            <td>{pageId}</td>
          </tr>
        </tbody>
      </table>
    </WikidotMessage>
  )

  addMessage(message)
  setTimeout(() => {
    window.scrollTo(window.scrollX, document.body.scrollTop)
  }, 1)
}

export default WikidotMessage
