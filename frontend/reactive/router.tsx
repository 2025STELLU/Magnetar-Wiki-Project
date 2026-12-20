import * as React from 'react'
import { Suspense, lazy } from 'react'
import { HelmetProvider } from 'react-helmet-async'
import { createBrowserRouter, createRoutesFromElements, Route, RouterProvider } from 'react-router-dom'
import { ThemeProvider } from 'styled-components'
import ConfigContextProvider from '~reactive/config'
import { IConfigContext } from '~reactive/config/ConfigContext.types'
import Favourites from '~reactive/pages/favourites'
import LikedPosts from '~reactive/pages/liked-posts'
import Messages from '~reactive/pages/messages'
import MyTickets, { MyTicket } from '~reactive/pages/my-tickets'
import Notifications from '~reactive/pages/notifications'
import Ratings from '~reactive/pages/ratings'
import { Paths } from '~reactive/paths'
import { SYSTEM_THEME } from '~reactive/theme/Theme.consts'

// The console is for staff only; readers never pay for it.
const Console = lazy(() => import('~reactive/pages/console'))

export default function ReactivePage() {
  const reactiveRoot: HTMLElement = document.querySelector('#reactive-root')!
  const config: IConfigContext = JSON.parse(reactiveRoot.dataset.config!)

  if (config.user.type !== 'normal') {
    window.location.href = `/-/login?to=${encodeURIComponent(window.location.href)}`
    return null
  }

  return <AuthenticatedPage config={config} />
}

const routes = createRoutesFromElements(
  <>
    <Route path={`${Paths.notifications}/*`} element={<Notifications />} />
    <Route path={Paths.messages} element={<Messages />} />
    <Route path={`${Paths.messages}/:user_id`} element={<Messages />} />
    <Route path={Paths.favourites} element={<Favourites />} />
    <Route path={Paths.ratings} element={<Ratings />} />
    <Route path={Paths.likedPosts} element={<LikedPosts />} />
    <Route path={Paths.myTickets} element={<MyTickets />} />
    <Route path={Paths.myTicket} element={<MyTicket />} />
    <Route path={`${Paths.console}/*`} element={<Suspense fallback={null}><Console /></Suspense>} />
  </>,
)

function AuthenticatedPage({ config }: { config: IConfigContext }) {
  const [router] = React.useState(() => createBrowserRouter(routes, { basename: '/-' }))

  return (
    <HelmetProvider>
      <ConfigContextProvider config={config}>
        <ThemeProvider theme={SYSTEM_THEME}>
          <RouterProvider router={router} />
        </ThemeProvider>
      </ConfigContextProvider>
    </HelmetProvider>
  )
}
