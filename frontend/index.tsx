import React, { Suspense, lazy } from 'react'
import { setLanguage } from '~util/i18n'
import { renderTo } from '~util/react-render-into'
import './articles/auto-resize-iframe'
import { makeButtons } from './articles/buttons'
import { makeCodeBlock } from './articles/codeblock'
import { makeCollapsible } from './articles/collapsible'
import { makeDate } from './articles/date'
import { makeFootnote } from './articles/footnote'
import { makeInterwiki } from './articles/interwiki'
import { makeLightbox } from './articles/lightbox'
import { makeListPages } from './articles/list-pages'
import { makeNewPageModule } from './articles/newpage'
import { makeStarsRateModule } from './articles/rate-stars'
import { makeUpDownRateModule } from './articles/rate-updown'
import { makeRefForm } from './articles/ref-form'
import { makeSiteChanges } from './articles/site-changes'
import { makeTabView } from './articles/tabview'
import { makeTOC } from './articles/toc'
import { makeTopBar } from './articles/top-bar'
import { makeWantedPages } from './articles/wanted-pages'
import ForumNewPost from './entrypoints/forum-new-post'
import ForumNewThread from './entrypoints/forum-new-thread'
import ForumPostOptions from './entrypoints/forum-post-options'
import ForumThreadOptions from './entrypoints/forum-thread-options'
import { attachApiMessageListener } from './entrypoints/messages-api-interface'
import Page404 from './entrypoints/page-404'
import PageLoginStatus from './entrypoints/page-login-status'
import PageOptions from './entrypoints/page-options'
import SearchModule from './entrypoints/search'
import { attachUserActions } from './entrypoints/user-actions'
import PostLikes from './forum/post-likes'
import { makeRecentPosts } from './forum/recent-posts-pagination'
import { makeForumThread } from './forum/thread-pagination'
import ReactivePage from './reactive/router'
import { makePasswordToggle } from './util/password'
import { isSiteSearchPath } from '~util/site-search'

// The page already declares its language for the browser, so the bundle reads
// the same attribute instead of being told a second time.
setLanguage(document.documentElement.lang)

// Only the admin screen draws the graph, so sigma and graphology stay out of
// the bundle every reader downloads.
const AdminSusUsers = lazy(() => import('./entrypoints/admin-sus-users'))
// Only pages inside a universe draw anything, so the header loads on demand.
const WorkHeader = lazy(() => import('./articles/work-header'))
const AuthorWorks = lazy(() => import('./articles/author-works'))
const Chat = lazy(() => import('./chat/room-page'))

function mountWorkHeader(pageId: string) {
  const content = document.querySelector('#page-content')
  if (!content || !pageId || document.querySelector('.w-work-header-root')) return
  const head = document.createElement('div')
  head.className = 'w-work-header-root'
  content.before(head)
  const foot = document.createElement('div')
  foot.className = 'w-work-footer-root'
  content.after(foot)
  renderTo(head, <Suspense fallback={null}><WorkHeader pageId={pageId} footer={foot} /></Suspense>)
}

attachApiMessageListener()
makeButtons()
makeLightbox()

// Posts also arrive after the first load, when a thread changes page or a reply
// is saved, so the like widget is mounted wherever one appears, once.
function makePostLikes(node: HTMLElement) {
  if ((node as any)._postLikes) return
  ;(node as any)._postLikes = true
  const props = { postId: Number(node.dataset.postId), liked: node.dataset.liked === 'true', count: Number(node.dataset.count) }
  node.innerHTML = ''
  renderTo(node, <PostLikes {...props} />)
}

window.addEventListener('DOMContentLoaded', () => {
  const chat = document.getElementById('magnetar-chat')
  if (chat) renderTo(chat, <Suspense fallback={null}><Chat /></Suspense>)
  document.querySelectorAll('#create-new-page').forEach((node: HTMLElement) => renderTo(node, <Page404 {...JSON.parse(node.dataset.config!)} />))
  document.querySelectorAll('#page-options-container').forEach((node: HTMLElement) => {
    const config = JSON.parse(node.dataset.config!)
    renderTo(node, <PageOptions {...config} pageInfo={node.querySelector('#page-info')?.innerHTML} />)
    mountWorkHeader(config.pageId)
  })
  document.querySelectorAll('#login-status').forEach((node: HTMLElement) => renderTo(node, <PageLoginStatus {...JSON.parse(node.dataset.config!)} />))
  document
    .querySelectorAll('.w-forum-new-thread')
    .forEach((node: HTMLElement) => renderTo(node, <ForumNewThread {...JSON.parse(node.dataset.config!)} />))
  document
    .querySelectorAll('.w-forum-new-post')
    .forEach((node: HTMLElement) => renderTo(node, <ForumNewPost {...JSON.parse(node.dataset.config!)} />))
  document
    .querySelectorAll('.w-forum-thread-options')
    .forEach((node: HTMLElement) => renderTo(node, <ForumThreadOptions {...JSON.parse(node.dataset.config!)} />))

  makePasswordToggle()
  // The avatar field on the settings page gets a cropper, loaded only there.
  document.querySelectorAll('input[type=file][name=avatar]').forEach((node: HTMLInputElement) => {
    import('./util/avatar-crop').then(m => m.attachAvatarCrop(node))
  })
  // The 星海 preset asks for its live starfield through a CSS custom property;
  // every other theme leaves it unset and never downloads the module.
  if (getComputedStyle(document.documentElement).getPropertyValue('--mw-cosmos').trim() === '1') {
    import('./util/cosmos-sky').then(m => m.startCosmosSky())
  }
  const nebulaHeader = document.getElementById('header')
  if (nebulaHeader && getComputedStyle(nebulaHeader).getPropertyValue('--nebula-clock').trim() === '1') {
    import('./util/nebula-daypart').then(m => m.startNebulaDaypart(nebulaHeader))
  }
  attachUserActions()
  makeTopBar()

  // add new things here!
  const processNode = (node: HTMLElement) => {
    try {
      if (!node.classList || node.classList.contains('w-fake-node')) return
      if (node.classList.contains('w-collapsible')) {
        makeCollapsible(node)
      } else if (node.classList.contains('w-tabview')) {
        makeTabView(node)
      } else if (node.classList.contains('w-rate-module')) {
        makeUpDownRateModule(node)
      } else if (node.classList.contains('w-stars-rate-module')) {
        makeStarsRateModule(node)
      } else if (node.classList.contains('w-list-pages')) {
        makeListPages(node)
      } else if (node.classList.contains('w-wanted-pages')) {
        makeWantedPages(node)
      } else if (node.classList.contains('w-toc')) {
        makeTOC(node)
      } else if (node.classList.contains('w-post-likes')) {
        makePostLikes(node)
      } else if (node.classList.contains('w-forum-post-options')) {
        renderTo(node, <ForumPostOptions {...JSON.parse(node.dataset.config!)} />)
      } else if (node.classList.contains('w-forum-thread')) {
        makeForumThread(node)
      } else if (node.classList.contains('w-forum-recent-posts')) {
        makeRecentPosts(node)
      } else if (node.classList.contains('w-site-changes')) {
        makeSiteChanges(node)
      } else if (node.classList.contains('w-date')) {
        makeDate(node)
      } else if (node.classList.contains('w-footnoteref')) {
        makeFootnote(node)
      } else if (node.classList.contains('w-code')) {
        makeCodeBlock(node)
      } else if (node.classList.contains('w-ref-form')) {
        makeRefForm(node)
      } else if (node.classList.contains('w-newpage-module')) {
        makeNewPageModule(node)
      } else if (node.classList.contains('w-interwiki')) {
        makeInterwiki(node)
      } else if (node.classList.contains('w-admin-sus-users')) {
        renderTo(
          node,
          <Suspense fallback={null}>
            <AdminSusUsers />
          </Suspense>,
        )
      } else if (node.classList.contains('w-author-works')) {
        const config = JSON.parse(node.dataset.config!)
        renderTo(node, <Suspense fallback={null}><AuthorWorks userId={config.userId} signedIn={config.signedIn === true} /></Suspense>)
      } else if (node.classList.contains('w-search-module')) {
        const config = JSON.parse(node.dataset.config!)
        // Extra modules on the same page still keep independent form state.
        const ownsAddress = config.siteSearch === true && isSiteSearchPath(location.pathname) &&
          document.querySelector('#page-content .w-search-module') === node
        renderTo(node, <SearchModule {...config} ownsAddress={ownsAddress} />)
      }
    } catch (e) {
      console.error('Failed to process node', node, e)
    }
  }

  // enable collapsibles that loaded with HTML
  document.querySelectorAll('*').forEach((node: HTMLElement) => {
    if (node.nodeType === Node.ELEMENT_NODE) {
      processNode(node)
    }
  })

  const reactiveRoot: HTMLElement | null = document.querySelector('#reactive-root')
  if (reactiveRoot) {
    renderTo(reactiveRoot, <ReactivePage />)
  }

  // establish watcher. will be used later for things like TabView too
  const observer = new MutationObserver(mutationList => {
    mutationList.forEach(record => {
      if (record.type === 'childList') {
        record.addedNodes.forEach((node: HTMLElement) => {
          if (node.nodeType !== Node.ELEMENT_NODE) {
            return
          }
          processNode(node)
          node.querySelectorAll('*').forEach((subnode: HTMLElement) => {
            if (subnode.nodeType === Node.ELEMENT_NODE) {
              processNode(subnode)
            }
          })
        })
      } else if (record.type === 'attributes') {
        if (record.attributeName === 'class' && record.target) {
          processNode(record.target as HTMLElement)
        }
      }
    })
  })

  observer.observe(document.body, {
    childList: true,
    subtree: true,
  })
})
