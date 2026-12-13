import styled, { createGlobalStyle } from 'styled-components'

export const RootStyles = createGlobalStyle`
  *, *::before, *::after {
    box-sizing: border-box;
  }

  html, body {
    background: ${({ theme }) => theme.windowBackground};
    color: ${({ theme }) => theme.foreground};
    font-family: var(--mw-font, system-ui, 'Microsoft YaHei', sans-serif);
    font-size: 15px;
    line-height: 1.55;
    -webkit-font-smoothing: antialiased;
    text-rendering: optimizeLegibility;
    margin: 0;
    padding: 0;
    min-height: 100vh;
  }

  :where(#reactive-root) a:not([class]) {
    color: ${({ theme }) => theme.accent};
  }

  :where(#reactive-root) a:not([class]):hover {
    color: ${({ theme }) => theme.primary};
  }

  #reactive-root :focus-visible {
    outline: 2px solid ${({ theme }) => theme.accent};
    outline-offset: 2px;
  }

  ::selection {
    background: ${({ theme }) => theme.uiSelection};
    color: ${({ theme }) => theme.uiSelectionForeground};
  }
`

export const Container = styled.div`
  min-height: 100vh;
  display: flex;
  flex-direction: column;
  background: ${({ theme }) => theme.windowBackground};
`

export const MainContainer = styled.main`
  width: calc(100% - 32px);
  min-width: 0;
  max-width: 900px;
  margin: 24px auto;
  padding: clamp(20px, 4vw, 36px);
  background: ${({ theme }) => theme.uiBackground};
  border: 1px solid ${({ theme }) => theme.uiBorder};
  border-radius: var(--mw-radius, 14px);
  box-shadow: 0 14px 52px -20px rgb(20 44 104 / .2);
  overflow-wrap: anywhere;

  & :is(input, textarea, select) {
    background: ${({ theme }) => theme.uiBackground};
    color: ${({ theme }) => theme.foreground};
  }
  & :is(input, textarea, select, button) { border-radius: 8px; }

  @media (prefers-reduced-motion: no-preference) {
    animation: mw-member-open .24s ease-out;
    @keyframes mw-member-open { from { opacity: 0; transform: translateY(8px); } }
    & :is(button, a) { transition: color .16s ease, background-color .16s ease; }
  }

  @media (max-width: 700px) {
    width: calc(100% - 16px);
    margin: 12px auto;
    padding: 18px 14px;
    & :is(input, textarea, select) { font-size: 16px; }
  }
`
