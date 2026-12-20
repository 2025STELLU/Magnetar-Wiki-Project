import { t } from '~util/i18n'
import { attachHovertip } from '~util/hovertip'
import { installDockHints } from '~util/dock-hints'
import { animatePanelHeight, followPanelHeight, keepTriggerVisible, prefersReducedMotion, revealPanel } from '~util/tool-panel-motion'
import React, { useEffect, useState } from 'react'
import ReactDOM from 'react-dom'
import { sprintf } from 'sprintf-js'
import { NotificationSubscriptionData, subscribeToNotifications, unsubscribeFromNotifications } from '../api/notifications'
import { RatingMode } from '../api/rate'
import ArticleAuthorship from '../articles/article-authorship'
import ArticleBacklinksView from '../articles/article-backlinks'
import ArticleChild from '../articles/article-child'
import ArticleComments, { useArticleComments } from '../articles/article-comments'
import ArticleDelete from '../articles/article-delete'
import ArticleEditor from '../articles/article-editor'
import ArticleFiles from '../articles/article-files'
import ArticleHistory from '../articles/article-history'
import ArticleLock from '../articles/article-lock'
import ArticleParent from '../articles/article-parent'
import ArticleFavourite, { usePageFavourite } from '../articles/article-favourite'
import ArticleRating from '../articles/article-rating'
import { usePageRating } from '../articles/article-rating-model'
import ArticleRename from '../articles/article-rename'
import ArticleSource from '../articles/article-source'
import ArticleTags from '../articles/article-tags'
import ArticleDock from '../articles/article-dock'
import useConstCallback from '../util/const-callback'
import WikidotModal from '../util/wikidot-modal'

interface Props {
  pageId: string
  optionsEnabled?: boolean
  editable?: boolean
  lockable?: boolean
  tagable?: boolean
  rating?: number
  ratingVotes?: number
  ratingPopularity?: number
  ratingMode?: RatingMode
  pathParams?: { [key: string]: string }
  canRate?: boolean
  isAnonymous?: boolean
  canDelete?: boolean
  canComment?: boolean
  canViewComments?: boolean
  commentThread?: string
  commentCount?: number
  canCreateTags?: boolean
  canManageFiles?: boolean
  canRename?: boolean
  canCreateHere?: boolean
  canManageAuthors?: boolean
  canResetVotes?: boolean
  canWatch?: boolean
  isWatching?: boolean
  favourites?: number
  isFavourited?: boolean
  preferences?: { [key: string]: any }
  pageInfo?: string
  articleId?: number
  dockHidden?: string[]
  canManageDock?: boolean
}

type SubViewType =
  | 'edit'
  | 'rating'
  | 'favourite'
  | 'comments'
  | 'tags'
  | 'history'
  | 'source'
  | 'parent'
  | 'child'
  | 'lock'
  | 'rename'
  | 'files'
  | 'delete'
  | 'backlinks'
  | 'authorship'
  | 'dock'
  | null

const PANEL_TRIGGERS: Record<Exclude<SubViewType, 'edit' | null>, string> = {
  rating: 'pagerate-button',
  favourite: 'favourite-button',
  comments: 'discuss-button',
  tags: 'tags-button',
  history: 'history-button',
  source: 'view-source-button',
  parent: 'parent-page-button',
  child: 'child-page-button',
  lock: 'page-block-button',
  rename: 'rename-move-button',
  files: 'files-button',
  delete: 'delete-button',
  backlinks: 'backlinks-button',
  authorship: 'view-authorship-button',
  dock: 'dock-settings-button',
}

const BUTTON_HINTS: [string, string][] = [
  ['edit-button', 'page-options.hint.edit'],
  ['pagerate-button', 'page-options.hint.rate'],
  ['favourite-button', 'page-options.hint.favourite'],
  ['tags-button', 'page-options.hint.tags'],
  ['discuss-button', 'page-options.hint.discuss'],
  ['history-button', 'page-options.hint.history'],
  ['files-button', 'page-options.hint.files'],
  ['more-options-button', 'page-options.hint.more'],
  ['backlinks-button', 'page-options.hint.backlinks'],
  ['view-source-button', 'page-options.hint.source'],
  ['view-authorship-button', 'page-options.hint.authorship'],
  ['dock-settings-button', 'page-options.hint.dock'],
  ['parent-page-button', 'page-options.hint.parent'],
  ['child-page-button', 'page-options.hint.new-child'],
  ['page-block-button', 'page-options.hint.lock'],
  ['rename-move-button', 'page-options.hint.rename'],
  ['delete-button', 'page-options.hint.delete'],
]

const PANEL_LABELS: Record<keyof typeof PANEL_TRIGGERS, string> = {
  rating: 'page-options.rate',
  favourite: 'page-options.favourite',
  comments: 'page-options.discuss',
  tags: 'page-options.tags',
  history: 'page-options.history',
  source: 'page-options.source',
  parent: 'page-options.parent',
  child: 'page-options.new-child',
  lock: 'page-options.lock',
  rename: 'page-options.rename',
  files: 'page-options.files',
  delete: 'page-options.delete',
  backlinks: 'page-options.backlinks',
  authorship: 'page-options.authorship',
  dock: 'page-options.dock.title',
}

const onLinkSpace = (e: React.KeyboardEvent<HTMLAnchorElement>) => {
  if (e.key !== ' ') return
  e.preventDefault()
  if (!e.repeat) e.currentTarget.click()
}

const PageOptions: React.FC<Props> = ({
  pageId,
  optionsEnabled,
  editable,
  lockable,
  tagable,
  rating,
  ratingVotes,
  ratingPopularity,
  ratingMode,
  favourites,
  isFavourited,
  pathParams,
  canRate,
  isAnonymous,
  canDelete,
  canComment,
  canViewComments,
  commentThread,
  commentCount,
  canCreateTags,
  canManageFiles,
  canRename,
  canCreateHere,
  canManageAuthors,
  canResetVotes,
  canWatch,
  isWatching,
  preferences,
  pageInfo,
  articleId,
  dockHidden,
  canManageDock,
}: Props) => {
  const [dockOff, setDockOff] = useState<string[]>(() => dockHidden ?? [])
  const isOff = (part: string) => dockOff.includes('all') || dockOff.includes(part)
  // Readers never see a part turned off; superusers see it marked, so they can bring it back.
  const shows = (part: string) => canManageDock || !isOff(part)
  const dockMark = (part: string) => (canManageDock && isOff(part) ? { 'data-dock-off': true } : {})
  const [subView, selectSubView] = useState<SubViewType>(null)
  const [closingTool, setClosingTool] = useState(false)
  const reader = document.body.classList.contains('mw-reader')
  const panelRef = React.useRef<HTMLDivElement>(null)
  const previousHeight = React.useRef<number | null>(null)
  const keyboardOpen = React.useRef(false)
  const closedTrigger = React.useRef<HTMLElement | null>(null)
  const panelMotion = React.useRef<ReturnType<typeof followPanelHeight> | null>(null)
  const cancelScroll = React.useRef<(() => void) | null>(null)
  const closing = React.useRef<(() => void) | null>(null)
  const getTrigger = (tool: keyof typeof PANEL_TRIGGERS) => {
    const trigger = document.getElementById(PANEL_TRIGGERS[tool])
    // Collapsing "More" must not send keyboard focus to an inert action.
    return trigger && !trigger.closest('[inert], [hidden]')
      ? trigger
      : document.getElementById('more-options-button')
  }
  React.useLayoutEffect(() => {
    const panel = panelRef.current
    const stage = panel?.parentElement
    const from = previousHeight.current
    previousHeight.current = null
    if (!panel || !stage) {
      if (document.activeElement === closedTrigger.current) keepTriggerVisible(closedTrigger.current)
      closedTrigger.current = null
      return
    }
    if (keyboardOpen.current) panel.focus({ preventScroll: true })
    keyboardOpen.current = false
    const motion = followPanelHeight(stage, panel, from)
    panelMotion.current = motion
    cancelScroll.current = revealPanel(panel)
    return () => {
      closing.current?.()
      closing.current = null
      cancelScroll.current?.()
      cancelScroll.current = null
      motion.dispose()
      panelMotion.current = null
    }
  }, [subView])

  const setSubView = useConstCallback((next: SubViewType) => {
    const panel = panelRef.current
    // Capture the actual frame before cancelling an exit or changing tool.
    const height = panel?.parentElement?.getBoundingClientRect().height ?? null
    const exit = closing.current
    if (exit) {
      exit()
      closing.current = null
      setClosingTool(false)
      if (panel) panel.inert = false
    }
    const keyboard = next !== null && next !== 'edit' && document.activeElement === getTrigger(next) &&
      Boolean(document.activeElement?.matches(':focus-visible'))
    if (next === subView && panel) {
      cancelScroll.current?.()
      if (keyboard) panel.focus({ preventScroll: true })
      if (exit && height !== null) panelMotion.current?.resize(height)
      cancelScroll.current = revealPanel(panel)
      return
    }
    if (next !== subView) {
      closedTrigger.current = null
      previousHeight.current = height
      keyboardOpen.current = keyboard
      selectSubView(next)
    }
  })
  const [extOptions, setExtOptions] = useState(false)
  const [isNewEditor, setIsNewEditor] = useState(false)
  const [isNowWatching, setIsNowWatching] = useState(Boolean(isWatching))
  const [watchPending, setWatchPending] = useState(false)
  const [watchError, setWatchError] = useState('')
  const watchInFlight = React.useRef(false)
  const comments = useArticleComments(pageId, subView === 'comments', commentCount ?? 0, commentThread)
  const favourite = usePageFavourite(pageId, subView === 'favourite', {
    favourited: Boolean(isFavourited),
    favourites: favourites ?? 0,
  })
  const mayVote = Boolean(canRate && !isAnonymous)
  const pageRating = usePageRating(pageId, subView === 'rating', {
    mode: ratingMode ?? 'disabled', rating: rating ?? 0, voteCount: ratingVotes ?? 0, popularity: ratingPopularity ?? 0,
  }, mayVote, Boolean(canResetVotes))
  const [error, setError] = useState('')
  const [onCancelNewEditor, setOnCancelNewEditor] = useState<() => void>()

  useEffect(() => {
    ;(window as any)._openNewEditor = (func?: () => void) => {
      if (!(optionsEnabled ? editable : canCreateHere)) {
        setError(t('page-options.edit-forbidden'))
        func?.()
        return
      }
      setOnCancelNewEditor(() => func)
      if (optionsEnabled) {
        setSubView('edit')
      } else {
        setIsNewEditor(true)
      }
    }
    if (pathParams?.['edit']) (window as any)._openNewEditor()
  }, [])

  // Hints are tied to the visible buttons, never to the pointer or the editor.
  useEffect(() => {
    if (!optionsEnabled || isNewEditor || subView === 'edit') return
    if (document.body.classList.contains('mw-reader')) {
      return installDockHints(new Map(BUTTON_HINTS.map(([id, key]) => [id, t(key)])))
    }
    for (const [id, key] of BUTTON_HINTS) {
      const button = document.getElementById(id)
      if (button) attachHovertip(button, t(key))
    }
  }, [optionsEnabled, isNewEditor, subView === 'edit', extOptions])

  const onEdit = useConstCallback(e => {
    e.preventDefault()
    e.stopPropagation()
    setSubView('edit')
  })

  const onComments = useConstCallback(e => {
    if (!document.body.classList.contains('mw-reader') || e.ctrlKey || e.metaKey || e.shiftKey || e.altKey || e.button !== 0) return
    e.preventDefault()
    e.stopPropagation()
    setSubView('comments')
  })

  const onFavourite = useConstCallback(e => {
    e.preventDefault()
    e.stopPropagation()
    setSubView('favourite')
  })

  const onRate = useConstCallback(e => {
    e.preventDefault()
    e.stopPropagation()
    setSubView('rating')
  })

  const onTags = useConstCallback(e => {
    e.preventDefault()
    e.stopPropagation()
    setSubView('tags')
  })

  const onCancelSubView = useConstCallback(() => {
    if (isNewEditor && onCancelNewEditor) {
      onCancelNewEditor()
    }
    setIsNewEditor(false)
    if (closing.current) return
    const panel = panelRef.current
    const stage = panel?.parentElement
    const trigger = subView && subView !== 'edit' ? getTrigger(subView) : null
    cancelScroll.current?.()
    cancelScroll.current = null

    const restoreFocus = panel?.contains(document.activeElement)
    if (restoreFocus) trigger?.focus({ preventScroll: true })
    const unmount = () => {
      // Restore visibility after React has removed the panel, not while the
      // disappearing height still contributes to the scroll range.
      closedTrigger.current = restoreFocus ? trigger : null
      selectSubView(null)
      setClosingTool(false)
    }
    if (!panel || !stage || !stage.animate || prefersReducedMotion()) {
      unmount()
      return
    }

    const from = stage.getBoundingClientRect().height
    const style = getComputedStyle(stage)
    const collapsed = [style.paddingTop, style.paddingBottom, style.borderTopWidth, style.borderBottomWidth]
      .reduce((sum, value) => sum + (parseFloat(value) || 0), 0)
    panel.inert = true
    setClosingTool(true)
    panelMotion.current?.stop()
    const height = animatePanelHeight(stage, from, collapsed, true)
    const fade = panel.animate([{ opacity: getComputedStyle(panel).opacity }, { opacity: 0 }], {
      duration: 175, easing: 'ease-out', fill: 'both',
    })
    const preference = window.matchMedia('(prefers-reduced-motion: reduce)')
    const finish = () => {
      if (closing.current === cancel) unmount()
    }
    const onPreference = () => { if (preference.matches) finish() }
    const cancel = () => {
      height.onfinish = null
      height.cancel()
      fade.cancel()
      preference.removeEventListener?.('change', onPreference)
    }
    closing.current = cancel
    height.onfinish = finish
    preference.addEventListener?.('change', onPreference)
  })

  const onHistory = useConstCallback(e => {
    e.preventDefault()
    e.stopPropagation()
    setSubView('history')
  })

  const onFiles = useConstCallback(e => {
    e.preventDefault()
    e.stopPropagation()
    setSubView('files')
  })

  const onSource = useConstCallback(e => {
    e.preventDefault()
    e.stopPropagation()
    setSubView('source')
  })

  const onParent = useConstCallback(e => {
    e.preventDefault()
    e.stopPropagation()
    setSubView('parent')
  })

  const onChild = useConstCallback(e => {
    e.preventDefault()
    e.stopPropagation()
    setSubView('child')
  })

  const onLock = useConstCallback(e => {
    e.preventDefault()
    e.stopPropagation()
    setSubView('lock')
  })

  const onRename = useConstCallback(e => {
    e.preventDefault()
    e.stopPropagation()
    setSubView('rename')
  })

  const onDelete = useConstCallback(e => {
    e.preventDefault()
    e.stopPropagation()
    setSubView('delete')
  })

  const onBacklinks = useConstCallback(e => {
    e.preventDefault()
    e.stopPropagation()
    setSubView('backlinks')
  })

  const onDock = useConstCallback(e => {
    e.preventDefault()
    e.stopPropagation()
    setSubView('dock')
  })

  const onAuthorship = useConstCallback(e => {
    e.preventDefault()
    e.stopPropagation()
    setSubView('authorship')
  })

  const onWatch = useConstCallback(async (e: React.MouseEvent<HTMLAnchorElement>) => {
    e.preventDefault()
    e.stopPropagation()
    if (watchInFlight.current) return

    const request: NotificationSubscriptionData = e.currentTarget.id === 'watchThread'
      ? { forumThreadId: +(pathParams?.t ?? '-1') }
      : { pageId }
    const action = isNowWatching ? unsubscribeFromNotifications : subscribeToNotifications

    // A ref gates same-frame activations before React can show aria-busy.
    watchInFlight.current = true
    setWatchPending(true)
    setWatchError('')
    try {
      const result = await action(request)
      if (result?.status !== 'ok') {
        setWatchError(t('page-options.watch-error'))
        return
      }
      setIsNowWatching(!isNowWatching)
    } catch (error: any) {
      setWatchError(error?.error || t('page-options.watch-error'))
    } finally {
      watchInFlight.current = false
      setWatchPending(false)
    }
  })

  const onCloseError = useConstCallback(() => {
    setError('')
  })

  const moreRef = React.useRef<HTMLDivElement>(null)
  React.useLayoutEffect(() => {
    if (moreRef.current) moreRef.current.inert = !extOptions
  }, [extOptions, subView, isNewEditor])
  const toggleExtOptions = useConstCallback((e: React.MouseEvent<HTMLAnchorElement>) => {
    e.preventDefault()
    e.stopPropagation()
    if (extOptions && moreRef.current?.contains(document.activeElement)) {
      e.currentTarget.focus({ preventScroll: true })
    }
    setExtOptions(open => !open)
  })

  const renderRating = useConstCallback(() => {
    const { mode, rating, voteCount } = pageRating.snapshot
    if (mode === 'updown') {
      return sprintf('%+d', rating)
    } else if (mode === 'stars') {
      return voteCount ? sprintf('%.1f', rating) : '—'
    } else {
      return 'n/a'
    }
  })

  const renderSubView = useConstCallback(() => {
    const content = pickSubView()
    const inline = subView && subView !== 'edit' && reader ? subView : null
    return ReactDOM.createPortal(
      inline ? (
        <div key={inline} ref={panelRef} className="mw-tool-panel" data-tool={inline}
          role="region" aria-label={t(PANEL_LABELS[inline])} tabIndex={-1}>
          {content}
        </div>
      ) : content,
      document.getElementById('action-area')!,
    )
  })

  const pickSubView = useConstCallback(() => {
    switch (subView) {
      case 'edit':
        return (
          <ArticleEditor
            pageId={pageId}
            pathParams={pathParams}
            useAdvancedEditor={preferences?.['qol__advanced_source_editor_enabled'] === true}
            onClose={onCancelSubView}
            previewTitleElement={document.getElementById('page-title') ?? undefined}
            previewBodyElement={document.getElementById('page-content') ?? undefined}
            previewStyleElements={() => Array.from(document.querySelectorAll<HTMLStyleElement>('style.computed-style'))}
          />
        )

      case 'rating':
        return (
          <ArticleRating
            model={pageRating}
            canRate={mayVote}
            isAnonymous={Boolean(isAnonymous)}
            canResetVotes={Boolean(canResetVotes)}
            onClose={onCancelSubView}
          />
        )

      case 'comments':
        return <ArticleComments model={comments} onClose={onCancelSubView} />

      case 'favourite':
        return <ArticleFavourite model={favourite} onClose={onCancelSubView} />

      case 'tags':
        return <ArticleTags pageId={pageId} onClose={onCancelSubView} canCreateTags={canCreateTags} />

      case 'history':
        return <ArticleHistory pageId={pageId} canRevert={Boolean(editable)} pathParams={pathParams} onClose={onCancelSubView} />

      case 'source':
        return <ArticleSource pageId={pageId} onClose={onCancelSubView} />

      case 'parent':
        return <ArticleParent pageId={pageId} onClose={onCancelSubView} />

      case 'child':
        return <ArticleChild pageId={pageId} onClose={onCancelSubView} />

      case 'lock':
        return <ArticleLock pageId={pageId} onClose={onCancelSubView} />

      case 'rename':
        return <ArticleRename pageId={pageId} onClose={onCancelSubView} />

      case 'files':
        return <ArticleFiles pageId={pageId} onClose={onCancelSubView} editable={Boolean(canManageFiles)} />

      case 'delete':
        return <ArticleDelete pageId={pageId} canDelete={canDelete} canRename={canRename} onClose={onCancelSubView} />

      case 'backlinks':
        return <ArticleBacklinksView pageId={pageId} onClose={onCancelSubView} />

      case 'authorship':
        return <ArticleAuthorship user={null} pageId={pageId} onClose={onCancelSubView} editable={canManageAuthors} />

      case 'dock':
        return articleId ? (
          <ArticleDock articleId={articleId} hidden={dockOff} onSaved={setDockOff} onClose={onCancelSubView} />
        ) : null

      default:
        return null
    }
  })

  const panelAttrs = (tool: keyof typeof PANEL_TRIGGERS) => ({
    id: PANEL_TRIGGERS[tool],
    'aria-controls': 'action-area',
    'aria-expanded': subView === tool && !closingTool,
  })

  if (subView === 'edit') return renderSubView()

  if (isNewEditor) {
    return (
      <ArticleEditor
        pageId={pageId}
        isNew
        pathParams={pathParams}
        useAdvancedEditor={preferences?.['qol__advanced_source_editor_enabled'] === true}
        onClose={onCancelSubView}
        previewTitleElement={document.getElementById('page-title') ?? undefined}
        previewBodyElement={document.getElementById('page-content') ?? undefined}
        previewStyleElements={() => Array.from(document.querySelectorAll<HTMLStyleElement>('style.computed-style'))}
      />
    )
  }

  // fix as wikidot
  const info = pageInfo !== undefined ? <div id="page-info" dangerouslySetInnerHTML={{ __html: pageInfo }} /> : null

  if (!optionsEnabled) {
    return info
  }

  const dockGone = !canManageDock && dockOff.includes('all')

  return (
    <>
      {info}
      {canWatch && (pageId === 'forum:thread' || !pageId.startsWith('forum:')) && (
        <div className="page-watch-options">
          <a href="#" role="button" id={pageId === 'forum:thread' ? 'watchThread' : 'watchPage'}
            data-watching={isNowWatching} aria-busy={watchPending} aria-disabled={watchPending}
            aria-describedby={watchError ? 'mw-watch-error' : undefined}
            onClick={onWatch} onKeyDown={onLinkSpace}>
            {reader && (
              <svg className="mw-watch-icon" viewBox="0 0 24 24" aria-hidden="true" focusable="false">
                <path className="mw-watch-bell" d="M18 9a6 6 0 0 0-12 0c0 5-2 7-2 7h16s-2-2-2-7M10 20a2 2 0 0 0 4 0"
                  fill="none" stroke="currentColor" strokeWidth="2" strokeLinecap="round" strokeLinejoin="round" />
                <path className="mw-watch-check" d="m5 12 4.5 4.5L19 7" pathLength="1"
                  fill="none" stroke="currentColor" strokeWidth="2.5" strokeLinecap="round" strokeLinejoin="round" />
              </svg>
            )}
            <span className="mw-watch-labels">
              <span>{t(isNowWatching ? 'page-options.watch-stop' : 'page-options.watch-start')}</span>
              {reader && <span className="mw-watch-reserve" aria-hidden="true">
                {t(isNowWatching ? 'page-options.watch-start' : 'page-options.watch-stop')}
              </span>}
            </span>
          </a>
          {watchError && <p id="mw-watch-error" role="alert">{watchError}</p>}
        </div>
      )}
      {error && (
        <WikidotModal buttons={[{ title: t('page-options.error-dismiss'), onClick: onCloseError }]} isError>
          <p>
            <strong>{t('page-options.error-label')}</strong> {error}
          </p>
        </WikidotModal>
      )}
      {!dockGone && <>
      <div id="page-options-bottom" className="page-options-bottom" {...dockMark('all')}>
        {editable && shows('edit') && (
          <a id="edit-button" className="btn btn-default" href="#" onClick={onEdit} {...dockMark('edit')}>
            {t('page-options.edit')}
          </a>
        )}
        {(pageRating.snapshot.mode !== 'disabled' || subView === 'rating') && shows('rating') && (
          <a {...panelAttrs('rating')} {...dockMark('rating')} className="btn btn-default" href="#" onClick={onRate}>
            {t('page-options.rate')} ({renderRating()})
          </a>
        )}
        {shows('favourite') && (
        <a {...panelAttrs('favourite')} {...dockMark('favourite')} className="btn btn-default" href="#" onClick={onFavourite}
          data-favourited={favourite.star.favourited}>
          {t(favourite.star.favourited ? 'page-options.favourited' : 'page-options.favourite')} ({favourite.star.favourites})
        </a>
        )}
        {tagable && shows('tags') && (
          <a {...panelAttrs('tags')} {...dockMark('tags')} className="btn btn-default" href="#" onClick={onTags}>
            {t('page-options.tags')}
          </a>
        )}
        {canViewComments && shows('comments') && (
          <a {...panelAttrs('comments')} {...dockMark('comments')} className="btn btn-default" href={comments.url} onClick={onComments}>
            {t('page-options.discuss')} ({comments.count})
          </a>
        )}
        {shows('history') && (
        <a {...panelAttrs('history')} {...dockMark('history')} className="btn btn-default" href="#" onClick={onHistory}>
          {t('page-options.history')}
        </a>
        )}
        {shows('files') && (
        <a {...panelAttrs('files')} {...dockMark('files')} className="btn btn-default" href="#" onClick={onFiles}>
          {t('page-options.files')}
        </a>
        )}
        {shows('more') && (
        <a {...dockMark('more')} id="more-options-button" className="btn btn-default" href="#" role="button" aria-expanded={extOptions} aria-controls="page-options-bottom-2" onClick={toggleExtOptions} onKeyDown={onLinkSpace}>
          <svg className="mw-dock-chevron" width="14" height="14" viewBox="0 0 16 16" fill="none" aria-hidden="true">
            <path d="M3.5 6 8 10.5 12.5 6" stroke="currentColor" strokeWidth="1.8" strokeLinecap="round" strokeLinejoin="round" />
          </svg>
          {t('page-options.more')}
        </a>
        )}
      </div>
      <div className="mw-more-disclosure" data-expanded={extOptions} hidden={!reader && !extOptions}>
        <div className="mw-more-clip" ref={moreRef} aria-hidden={!extOptions}>
          <div id="page-options-bottom-2" className="page-options-bottom form-actions">
            <a {...panelAttrs('backlinks')} className="btn btn-default" href="#" onClick={onBacklinks}>
              {t('page-options.backlinks')}
            </a>
            <a {...panelAttrs('source')} className="btn btn-default" href="#" onClick={onSource}>
              {t('page-options.source')}
            </a>
            <a {...panelAttrs('authorship')} className="btn btn-default" href="#" onClick={onAuthorship}>
              {t('page-options.authorship')}
            </a>
            {editable && (
              <a {...panelAttrs('parent')} className="btn btn-default" href="#" onClick={onParent}>
                {t('page-options.parent')}
              </a>
            )}
            {canCreateHere && (
              <a {...panelAttrs('child')} className="btn btn-default" href="#" onClick={onChild}>
                {t('page-options.new-child')}
              </a>
            )}
            {lockable && (
              <a {...panelAttrs('lock')} className="btn btn-default" href="#" onClick={onLock}>
                {t('page-options.lock')}
              </a>
            )}
            {canRename && (
              <a {...panelAttrs('rename')} className="btn btn-default" href="#" onClick={onRename}>
                {t('page-options.rename')}
              </a>
            )}
            {(canRename || canDelete) && (
              <a {...panelAttrs('delete')} className="btn btn-default" href="#" onClick={onDelete}>
                {t('page-options.delete')}
              </a>
            )}
            {canManageDock && articleId ? (
              <a {...panelAttrs('dock')} className="btn btn-default" href="#" onClick={onDock}>
                {t('page-options.dock.title')}
              </a>
            ) : null}
          </div>
        </div>
      </div>
      </>}
      {renderSubView()}
    </>
  )
}

export default PageOptions
