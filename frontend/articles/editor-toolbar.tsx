import * as React from 'react'
import styled from 'styled-components'
import { t } from '~util/i18n'
import { Format } from './markup'

const pinned: Format[] = ['bold', 'italic', 'underline', 'strike', 'heading', 'quote', 'link', 'image']
const categories = {
  text: ['mark', 'color', 'size', 'mono', 'raw', 'super', 'sub', 'span'],
  layout: ['list', 'numbered', 'indent', 'outdent', 'definition', 'left', 'center', 'right', 'justify'],
  structure: ['h1', 'h3', 'h4', 'rule', 'toc', 'table', 'div', 'fold', 'tabs'],
  media: ['alias', 'external', 'newWindow', 'anchor', 'jump', 'include', 'imageCenter', 'imageLeft', 'imageRight'],
  technical: ['code', 'css', 'html', 'inlineMath', 'math', 'footnote', 'footnotes', 'comment'],
} as const
type Category = keyof typeof categories
const groups = Object.keys(categories) as Category[]

// One 20-unit grid, inherited color and no icon fonts or external assets.
const tools: Record<Format | Category, string> = {
  bold: 'M5 3h6a3.5 3.5 0 0 1 0 7H5V3Zm0 7h7a3.5 3.5 0 0 1 0 7H5v-7Z',
  italic: 'M9 3h7M4 17h7M12.5 3l-5 14',
  underline: 'M5 3v6a5 5 0 0 0 10 0V3M3 17h14',
  strike: 'M15 6C15 2 5 2 5 6c0 1.5 1 2.2 3 2.8M3 10h14M12 11c2 .7 3 1.5 3 3 0 4-10 4-10 0',
  heading: 'M3 4v12M12 4v12M3 10h9M14.5 12q2-3 3.2-.7T15 17h3',
  quote: 'M3 9h5v6H3v-5q0-5 5-6M12 9h5v6h-5v-5q0-5 5-6',
  link: 'M8 6 10 4a4.25 4.25 0 0 1 6 6l-2 2M12 14l-2 2a4.25 4.25 0 0 1-6-6l2-2M7 13l6-6',
  image: 'M3 3h14v14H3zM3 14l4-4 3 3 3-4 4 5M8 7a1 1 0 1 1-2 0 1 1 0 1 1 2 0',
  text: 'M3 5V3h14v2M10 3v14M7 17h6',
  layout: 'M3 4h14M3 8h10M3 12h14M3 16h8',
  structure: 'M3 3h14v5H3zM3 12h5v5H3zM12 12h5v5h-5z',
  media: 'M4 4h12v12H4zM4 14l5-5 3 3 2-2 2 2M13 7h.3',
  technical: 'M6 5l-4 5 4 5M14 5l4 5-4 5M12 3 8 17',
  mark: 'M5 12 13 3l4 4-8 9zM6 13l-3 3h5M11 5l4 4M12 17h5',
  mono: 'M2 6V4h7v2M5.5 4v12M3 16h5M11 6V4h7v2M14.5 4v12M12 16h5',
  raw: 'M16 15a8 8 0 1 1 2-5c0 5-5 5-5 2V7m0 3a3 3 0 1 1-6 0 3 3 0 1 1 6 0',
  color: 'M5 13 10 3l5 10M7 10h6M3 17h14',
  size: 'M3 5V3h9v2M7.5 3v14M5 17h5M13 10V9h5v1M15.5 9v8',
  super: 'M3 8l8 9M11 8l-8 9M13 5a2 2 0 1 1 4 0c0 2-4 2-4 4h4',
  sub: 'M3 3l8 9M11 3l-8 9M13 13a2 2 0 1 1 4 0c0 2-4 2-4 4h4',
  span: 'M6 4H3v12h3M14 4h3v12h-3M7 10h6',
  list: 'M3 5h.5M3 10h.5M3 15h.5M7 5h10M7 10h10M7 15h10',
  numbered: 'M2 4l2-1v5M2 13a1.5 1.5 0 1 1 3 0c0 2-3 2-3 4h3M8 5h10M8 10h10M8 15h10',
  indent: 'M3 4h14M3 16h14M10 8h7M10 12h7M3 7l3 3-3 3',
  outdent: 'M3 4h14M3 16h14M10 8h7M10 12h7M6 7l-3 3 3 3',
  definition: 'M3 4h7M6 8h11M3 12h7M6 16h11',
  left: 'M3 4h14M3 8h9M3 12h14M3 16h9',
  center: 'M3 4h14M6 8h8M3 12h14M6 16h8',
  right: 'M3 4h14M8 8h9M3 12h14M8 16h9',
  justify: 'M3 4h14M3 8h14M3 12h14M3 16h14',
  h1: 'M3 4v12M11 4v12M3 10h8M14 11l2-2v8M14 17h4',
  h3: 'M3 4v12M11 4v12M3 10h8M14 9h2a2 2 0 0 1 0 4h-1 1a2 2 0 0 1 0 4h-2',
  h4: 'M3 4v12M11 4v12M3 10h8M16 9l-3 5h5M17 11v6',
  rule: 'M2 10h16M7 5h6M7 15h6',
  toc: 'M6 3h11M6 10h11M6 17h11M3 3v14M3 7h9M3 14h9',
  table: 'M2 4h16v12H2zM2 8h16M2 12h16M8 4v12',
  div: 'M7 3H3v14h4M13 3h4v14h-4M7 7h6v6H7z',
  fold: 'M3 3h14M3 17h14M7 6l3 3 3-3M7 14l3-3 3 3',
  tabs: 'M2 5h7l1 3h8v8H2zM12 5h5',
  alias: 'M3 6h8l6 5-6 5H3zM6 10.5h.3',
  external: 'M10 4H3v13h13v-7M12 3h5v5M17 3l-8 8',
  newWindow: 'M8 3h9v9H8zM5 8H3v9h9v-2M8 6h9',
  anchor: 'M12 5a2 2 0 1 1-4 0 2 2 0 1 1 4 0M10 7v10M6 10h8M3 12q1 5 7 5t7-5',
  jump: 'M7 4 5 16M13 4l-2 12M3 8h13M2 12h13M15 16h3v-3',
  include: 'M8 3H3v14h14v-6M7 10h5q4 0 4-6M10 7l-3 3 3 3',
  imageCenter: 'M3 3h14M3 17h14M5 6h10v8H5zM5 13l4-4 3 3',
  imageLeft: 'M3 4h8v8H3zM14 5h3M14 9h3M14 13h3M3 16h14M3 11l3-3 3 3',
  imageRight: 'M9 4h8v8H9zM3 5h3M3 9h3M3 13h3M3 16h14M9 11l3-3 3 3',
  code: 'M2 3h16v14H2zM5 7l3 3-3 3M10 13h4',
  css: 'M8 3Q5 3 5 7q0 3-3 3 3 0 3 3 0 4 3 4M12 3q3 0 3 4 0 3 3 3-3 0-3 3 0 4-3 4',
  html: 'M6 5l-4 5 4 5M14 5l4 5-4 5M12 3 8 17',
  inlineMath: 'M4 6h7M6 13h8M6 3v6M12 16h3',
  math: 'M2 10h3l3 6 3-13h7M13 8l5 7M18 8l-5 7',
  footnote: 'M4 4h6M4 9h6M4 14h12M13 4l2-1v7M13 10h4',
  footnotes: 'M2 3h16M4 8h.5M8 8h8M4 12h.5M8 12h8M4 16h.5M8 16h8',
  comment: 'M3 3h14v11H9l-5 3v-3H3zM6 7h8M6 10h5',
}

const Panel = styled.div`
  padding: 6px 8px 7px;
  background: var(--editor-chrome, var(--mw-bg, #f4f6fa));
  border: 1px solid var(--line);
  border-bottom: 0;
  border-radius: var(--editor-radius) var(--editor-radius) 0 0;
  min-width: 0;
  container-type: inline-size;

  .mw-markup-row,
  .mw-markup-tabs {
    display: flex;
    flex-wrap: wrap;
    gap: 3px;
    align-items: center;
  }

  .mw-markup-panels {
    display: grid;
  }
  .mw-markup-panels > .mw-markup-row {
    grid-area: 1 / 1;
    align-self: start;
  }
  .mw-markup-panels > [aria-hidden='true'] {
    visibility: hidden;
    pointer-events: none;
  }

  button {
    display: inline-flex;
    align-items: center;
    justify-content: center;
    flex: 0 0 auto;
    gap: 4px;
    min-height: 28px;
    margin: 0;
    padding: 3px 7px;
    appearance: none;
    cursor: pointer;
    border: 1px solid transparent;
    border-radius: 6px;
    box-shadow: none;
    color: var(--ink);
    background: transparent;
    font: 500 12.5px/1.4 var(--mw-font, system-ui, sans-serif);
    white-space: nowrap;
    text-transform: none;
  }
  button svg {
    color: var(--muted);
    flex: none;
  }
  button[data-markup='bold'] {
    font-weight: 720;
  }
  button[data-markup='italic'] svg {
    stroke-width: 2.1;
  }
  button[data-markup='bold'] svg {
    stroke-width: 2.5;
  }
  .mw-markup-tabs {
    margin: 5px 0;
    padding-block: 5px;
    border-block: 1px solid var(--line);
  }
  .mw-markup-tabs button {
    position: relative;
    color: var(--muted);
    font-size: 12px;
    font-weight: 600;
  }
  button[aria-selected='true'] {
    color: var(--ink);
    background: var(--soft);
    border-color: color-mix(in srgb, var(--accent) 21%, transparent);
  }
  button[aria-selected='true']::after {
    content: '';
    position: absolute;
    inset-inline: 5px;
    bottom: -7px;
    height: 2px;
    background: var(--accent);
  }
  button:is(:focus-visible, :hover):enabled {
    color: var(--accent);
    border-color: var(--line);
    background: var(--paper);
  }
  button:is([aria-selected='true'], :hover, :focus-visible) svg {
    color: currentColor;
  }
  @media (prefers-reduced-motion: no-preference) {
    @keyframes mw-tools-reveal {
      from {
        opacity: 0;
        transform: translateY(-3px);
      }
      to {
        opacity: 1;
        transform: translateY(0);
      }
    }
    .mw-markup-row[role='tabpanel']:not([aria-hidden='true']) {
      animation: mw-tools-reveal 190ms ease-out;
    }
    button {
      transition:
        background-color 150ms,
        color 150ms,
        border-color 150ms,
        transform 140ms,
        box-shadow 140ms;
    }
    button:hover:enabled {
      transform: translateY(-1px);
      box-shadow: 0 2px 5px rgb(14 33 70 / 8%);
    }
    button:active:enabled {
      transform: scale(0.96);
      box-shadow: none;
    }
  }
  @media (prefers-reduced-motion: reduce) {
    /* Cancel transitions already in flight when the preference changes. */
    button { transition: none; }
  }
  @media (any-pointer: coarse) {
    button {
      min-height: 35px;
    }
  }
  @container (max-width: 520px) {
    .mw-markup-row {
      display: grid;
      grid-template-columns: repeat(auto-fit, minmax(min(68px, 100%), 1fr));
    }
    button {
      min-width: 0;
      white-space: normal;
      overflow-wrap: anywhere;
      padding-inline: 0;
      font-size: 12px;
      gap: 2px;
      text-wrap: balance;
    }
    button svg {
      width: 14px;
      height: 14px;
    }
    .mw-markup-tabs {
      gap: 2px;
    }
    .mw-markup-tabs button {
      flex-grow: 1;
    }
    .mw-markup-tabs .tool-label-wide {
      display: none;
    }
  }
  @container (max-width: 320px) {
    .mw-markup-tabs {
      display: grid;
      grid-template-columns: repeat(5, minmax(0, 1fr));
    }
    .mw-markup-tabs button {
      flex-direction: column;
      gap: 2px;
      min-height: 44px;
    }
  }
  @container (min-width: 521px) {
    .mw-markup-tabs .tool-label-short {
      display: none;
    }
  }
`

const icon = (key: keyof typeof tools) => (
  <svg
    width="15"
    height="15"
    viewBox="0 0 20 20"
    fill="none"
    stroke="currentColor"
    strokeWidth="1.7"
    strokeLinecap="round"
    strokeLinejoin="round"
    aria-hidden="true"
    focusable="false"
  >
    <path d={tools[key]} />
  </svg>
)

interface Props {
  disabled: boolean
  onInsert: (kind: Format) => void
}

function moveInGroup(event: React.KeyboardEvent<HTMLDivElement>, switchTab?: (category: Category) => void) {
  if (event.altKey || event.metaKey || event.ctrlKey || event.shiftKey) return
  const list = [...event.currentTarget.querySelectorAll('button:not(:disabled)')] as HTMLButtonElement[]
  const at = list.indexOf(event.target as HTMLButtonElement)
  if (at === -1) return
  let next: number
  switch (event.key) {
    case 'ArrowRight':
      next = (at + 1) % list.length
      break
    case 'ArrowLeft':
      next = (at + list.length - 1) % list.length
      break
    case 'Home':
      next = 0
      break
    case 'End':
      next = list.length - 1
      break
    default:
      return
  }
  event.preventDefault()
  list[next].focus()
  switchTab?.(groups[next])
}

export const EditorToolbar = React.memo(({ disabled, onInsert }: Props) => {
  const [group, setGroup] = React.useState<Category>('text')
  const id = React.useId()

  const command = (kind: Format, inactive = false) => (
    <button key={kind} type="button" data-markup={kind} disabled={disabled || inactive} onMouseDown={e => e.preventDefault()} onClick={() => onInsert(kind)}>
      {icon(kind)}
      {t('articles.editor.' + kind)}
    </button>
  )

  return (
    <Panel className="editor-tools" role="group" aria-label={t('articles.editor.tools')}>
      <div className="mw-markup-row" role="group" aria-label={t('articles.editor.common')} onKeyDown={e => moveInGroup(e)}>
        {pinned.map(kind => command(kind))}
      </div>
      <div className="mw-markup-tabs" role="tablist" aria-label={t('articles.editor.categories')} onKeyDown={e => moveInGroup(e, setGroup)}>
        {groups.map(category => (
          <button
            key={category}
            type="button"
            data-toolset={category}
            id={id + category}
            role="tab"
            aria-controls={id + category + '-panel'}
            aria-selected={group === category}
            tabIndex={group === category ? 0 : -1}
            onClick={() => setGroup(category)}
          >
            {icon(category)}
            {category === 'media' || category === 'technical' ? (
              <>
                <span className="tool-label-wide">{t('articles.editor.' + category)}</span>
                <span className="tool-label-short">{t('articles.editor.' + category + '-short')}</span>
              </>
            ) : (
              t('articles.editor.' + category)
            )}
          </button>
        ))}
      </div>
      <div className="mw-markup-panels">
        {/* Measure the tallest category without making hidden controls reachable. */}
        {groups.map(category => (
          <div
            key={category}
            className="mw-markup-row"
            role="tabpanel"
            aria-labelledby={id + category}
            aria-hidden={category !== group}
            id={id + category + '-panel'}
            onKeyDown={e => moveInGroup(e)}
          >
            {categories[category].map(kind => command(kind, category !== group))}
          </div>
        ))}
      </div>
    </Panel>
  )
})
