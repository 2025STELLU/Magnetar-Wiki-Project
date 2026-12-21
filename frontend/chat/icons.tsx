import React from 'react'

const strokes = {
  radio: <><path d="M4 6a10 10 0 0 0 0 12M7.5 8.5a5.5 5.5 0 0 0 0 7M20 6a10 10 0 0 1 0 12m-3.5-9.5a5.5 5.5 0 0 1 0 7"/><circle cx="12" cy="12" r="1.6"/></>,
  hash: <path d="M10 3 7 21M17 3l-3 18M4 9h17M3 15h17"/>,
  lock: <><rect x="5" y="10" width="14" height="10" rx="2"/><path d="M8 10V7a4 4 0 0 1 8 0v3m-4 4v2"/></>,
  plus: <path d="M12 4v16M4 12h16"/>, close: <path d="m6 6 12 12M18 6 6 18"/>,
  refresh: <><path d="M20 5v5h-5M4 19v-5h5"/><path d="M6 8a7 7 0 0 1 12-2l2 3M4 15l2 3a7 7 0 0 0 12-2"/></>,
  search: <><circle cx="10" cy="10" r="6"/><path d="m15 15 6 6"/></>,
  down: <path d="m6 9 6 6 6-6"/>, arrow: <path d="m5 12 14 0m-6-6 6 6-6 6"/>,
  chat: <><path d="M20 5H4v12h4v4l5-4h7z"/><path d="M8 9h8m-8 4h5"/></>,
  send: <><path d="m3 11 18-8-6 18-3.5-7.5zM11.5 13.5 21 3"/></>,
  shield: <><path d="m12 3 8 3v6c0 4-4 7-8 9-4-2-8-5-8-9V6z"/><path d="m8.5 12 2.5 2.5 4.5-5"/></>,
  info: <><circle cx="12" cy="12" r="9"/><path d="M12 11v5m0-9v.5"/></>,
}
export function Glyph({ name }: { name: keyof typeof strokes }) {
  return <svg viewBox="0 0 24 24" width="18" height="18" fill="none" stroke="currentColor" strokeWidth="1.6" strokeLinecap="round" strokeLinejoin="round" aria-hidden="true" focusable="false">{strokes[name]}</svg>
}
