import styled, { createGlobalStyle } from 'styled-components'

// The member shell is separate from reader presets; scope tokens to this route.
export const LibrarySurface = createGlobalStyle`
  @media (prefers-color-scheme: dark) {
    #reactive-root {
      color-scheme: dark;
      --mw-bg: #0d1424;
      --mw-surface: #151f34;
      --mw-text: #eef4ff;
      --mw-muted: #b4c3dd;
      --mw-border: #384964;
      --mw-accent: #99bcff;
      --mw-accent-text: #0a1830;
      --mw-soft: #243858;
    }
  }
  #reactive-root > div > header a:focus-visible {
    outline-color: currentColor;
  }
`

export const Shelf = styled.section`
  --ink: ${({ theme }) => theme.foreground};
  --accent: ${({ theme }) => theme.accent};
  --muted: ${({ theme }) => theme.uiForeground};
  --line: ${({ theme }) => theme.uiBorder};
  --surface: ${({ theme }) => theme.uiBackground};
  --soft: ${({ theme }) => theme.higlightBackground};
  color: var(--ink);

  :is(header, nav button, .shelf-title, .actions, .find, footer, small, [role='status']) {
    display: flex;
    align-items: center;
    gap: 8px;
  }

  header {
    justify-content: space-between;
    padding-bottom: 16px;
    margin-bottom: 18px;
    border-bottom: 1px solid var(--line);
  }
  h1,
  h2 {
    margin: 0;
    line-height: 1.35;
  }
  h1 {
    font-size: clamp(21px, 3vw, 27px);
    font-weight: 680;
  }
  h2 {
    font-size: 18px;
    min-width: 0;
    margin-right: auto;
  }
  small,
  [role='status'] {
    color: var(--muted);
    font-size: 13px;
  }
  header small {
    margin-top: 6px;
    gap: 4px;
  }
  header small svg {
    width: 14px;
    height: 14px;
  }
  svg {
    flex: none;
  }

  button,
  input,
  select {
    font: inherit;
    min-width: 0;
    max-width: 100%;
    color: var(--ink);
    background: var(--surface);
    border: 1px solid var(--line);
    padding: 8px 10px;
    min-height: 36px;
    font-size: 14px;
  }
  select,
  button {
    cursor: pointer;
  }
  button {
    display: inline-flex;
    align-items: center;
    justify-content: center;
    gap: 5px;
    white-space: nowrap;
    font-weight: 550;
  }
  button:hover:not(:disabled),
  select:hover:not(:disabled) {
    border-color: var(--accent);
    color: var(--accent);
  }
  button:disabled,
  select:disabled {
    opacity: 0.65;
    cursor: default;
  }
  button.primary,
  button.danger {
    padding-inline: 14px;
    border: 0;
  }
  button.primary {
    background: var(--accent);
    color: ${({ theme }) => theme.primaryForeground};
  }
  button.danger {
    background: #ae3043;
    color: white;
  }
  button:is(.primary, .danger):hover:not(:disabled) {
    color: ${({ theme }) => theme.primaryForeground};
    filter: brightness(1.07);
  }
  button.danger:hover:not(:disabled) {
    color: white;
  }
  .shelf-grid {
    display: grid;
    grid-template-columns: minmax(146px, 24%) minmax(0, 1fr);
    gap: 22px;
  }
  nav {
    max-height: 62vh;
    overflow-y: auto;
    padding: 4px;
    margin: -4px;
  }
  nav button {
    border: none;
    width: 100%;
    justify-content: start;
    padding: 10px;
    text-align: start;
    margin-bottom: 3px;
    font-weight: 500;
    color: var(--muted);
  }
  nav button span {
    min-width: 0;
    white-space: normal;
  }
  nav button small {
    margin-left: auto;
    font-variant-numeric: tabular-nums;
  }
  nav button[aria-pressed='true'],
  nav button:not(:disabled):hover {
    background: var(--soft);
    color: var(--accent);
  }
  nav button[aria-pressed='true'] {
    font-weight: 650;
  }
  nav button:nth-child(3) {
    margin-top: 13px;
  }
  .compact-folders {
    display: none;
  }
  .shelf-title {
    min-height: 38px;
    margin-bottom: 13px;
    gap: 6px;
  }
  .shelf-title button {
    flex-shrink: 0;
  }
  .find {
    position: relative;
    color: var(--muted);
  }
  .find svg {
    position: absolute;
    left: 12px;
    pointer-events: none;
  }
  .find input {
    width: 100%;
    padding-left: 37px;
    min-height: 40px;
  }
  .find input::placeholder {
    color: var(--muted);
  }
  [role='status'] {
    min-height: 40px;
    font-variant-numeric: tabular-nums;
  }
  [role='status'] svg {
    color: var(--accent);
  }
  [role='alert'] {
    padding: 10px;
    background: var(--soft);
    color: var(--ink);
    border-left: 3px solid #b74550;
  }
  .empty {
    text-align: center;
    color: var(--muted);
    background: color-mix(in srgb, var(--soft) 40%, transparent);
    border-radius: 14px;
    padding: 34px 20px;
  }
  .empty > svg {
    width: 32px;
    height: 32px;
    color: var(--accent);
  }
  .empty p {
    margin: 8px auto 16px;
    max-width: 27em;
  }
  .empty button + button {
    margin-left: 6px;
  }
  ul {
    margin: 0;
    padding: 0;
    list-style: none;
  }
  li {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 12px;
    padding: 13px 2px;
    border-top: 1px solid var(--line);
  }
  li > div {
    min-width: 0;
  }
  li a {
    color: var(--ink);
    text-decoration: none;
    font-weight: 600;
    font-size: 16px;
  }
  li a:hover {
    color: var(--accent);
    text-decoration: underline;
    text-underline-offset: 0.2em;
  }
  li small {
    margin-top: 5px;
    gap: 5px 12px;
    flex-wrap: wrap;
  }
  time {
    font-variant-numeric: tabular-nums;
  }
  .actions {
    flex: none;
    gap: 4px;
  }
  .actions select {
    width: 122px;
    min-height: 34px;
    text-overflow: ellipsis;
  }
  .actions button {
    border-color: transparent;
    color: var(--muted);
    padding: 6px;
  }
  .actions button:hover:not(:disabled) {
    background: var(--soft);
    border-color: transparent;
  }
  ul + div {
    flex-wrap: wrap;
  }
  dialog {
    width: min(390px, calc(100% - 24px));
    max-width: calc(100% - 24px);
    padding: 23px;
    color: var(--ink);
    background: var(--surface);
    border: 1px solid var(--line);
    border-radius: 16px;
    box-shadow: 0 24px 80px #0d1e4244;
    overflow-wrap: anywhere;
  }
  dialog::backdrop {
    background: #08142c66;
  }
  dialog label {
    display: block;
    margin-top: 17px;
    font-size: 14px;
    color: var(--muted);
  }
  dialog input {
    width: 100%;
    margin: 6px 0;
  }
  dialog small,
  footer {
    justify-content: flex-end;
  }
  footer {
    margin-top: 20px;
  }
  @media (pointer: coarse), (max-width: 760px) {
    button,
    .actions button,
    .actions select,
    .compact-folders,
    .find input,
    dialog input {
      min-height: 44px;
    }
  }
  @media (max-width: 760px) {
    .shelf-grid {
      grid-template-columns: minmax(0, 1fr);
      gap: 14px;
    }
    nav {
      display: none;
    }
    .compact-folders {
      display: block;
      width: 100%;
    }
    header {
      margin-bottom: 16px;
      padding-bottom: 15px;
      flex-wrap: wrap;
    }
    .shelf-title {
      margin-bottom: 8px;
    }
    input,
    select {
      font-size: 16px;
    }
  }
  @media (max-width: 540px) {
    li {
      flex-direction: column;
      align-items: stretch;
      gap: 10px;
    }
    .actions select {
      flex: 1;
    }
    .actions {
      flex-wrap: wrap;
    }
    header small {
      max-width: 17em;
    }
  }
  @media (prefers-reduced-motion: no-preference) {
    @keyframes shelf-open {
      from {
        opacity: 0;
        transform: translateY(5px);
      }
    }
    dialog[open],
    li,
    .empty,
    [role='status'] svg {
      animation: shelf-open 0.22s ease-out;
    }
    nav button svg,
    button.primary svg {
      transition: transform 0.2s ease-out;
    }
    nav button[aria-pressed='true'] svg {
      transform: translateY(-1px) rotate(-5deg);
    }
    button.primary:hover svg {
      transform: rotate(90deg);
    }
  }
`
