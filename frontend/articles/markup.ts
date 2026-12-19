import { t } from '~util/i18n'

// UTF-16 offsets match both the textarea and Monaco APIs.
type Mode = 'inline' | 'lines' | 'block' | 'insert' | 'indent' | 'outdent'

function tool(before: string, after = '', mode: Mode = 'inline', sample = '') {
  return { before, after, mode, sample }
}

const block = (name: string, sample = '', args = '') => tool(`[[${name}${args}]]\n`, `\n[[/${name}]]`, 'block', sample)
const line = (prefix: string) => tool(prefix, '', 'lines')
const image = (align = '') => tool(`[[${align}image `, ']]', 'inline', 'image.png')

export const formats = {
  bold: tool('**', '**'),
  italic: tool('//', '//'),
  underline: tool('__', '__'),
  strike: tool('--', '--'),
  link: tool('[[[', ']]]', 'inline', 'page-name'),
  image: image(),
  heading: line('++ '),
  quote: line('> '),

  mark: tool('[[mark]]', '[[/mark]]'),
  mono: tool('{{', '}}'),
  raw: tool('@@', '@@'),
  color: tool('##3758c6|', '##'),
  size: tool('[[size 120%]]', '[[/size]]'),
  super: tool('[[sup]]', '[[/sup]]'),
  sub: tool('[[sub]]', '[[/sub]]'),
  span: tool('[[span class="note"]]', '[[/span]]'),

  list: line('* '),
  numbered: line('# '),
  indent: tool(' ', '', 'indent'),
  outdent: tool('', '', 'outdent'),
  definition: tool(': ', t('articles.editor.definition-ending'), 'block'),
  left: block('<'),
  center: block('='),
  right: block('>'),
  justify: block('=='),

  h1: line('+ '),
  h3: line('+++ '),
  h4: line('++++ '),
  rule: tool('----', '', 'insert'),
  toc: tool('[[toc]]', '', 'insert'),
  table: tool(t('articles.editor.table-header'), t('articles.editor.table-end'), 'block'),
  div: block('div', '', ' class="section"'),
  fold: block('collapsible', '', t('articles.editor.fold-labels')),
  tabs: tool(t('articles.editor.tabs-start'), t('articles.editor.tabs-end'), 'block'),

  alias: tool('[[[page-name|', ']]]'),
  external: tool('[https://example.com/ ', ']'),
  newWindow: tool('[*https://example.com/ ', ']'),
  anchor: tool('[[# ', ']]', 'inline', 'section'),
  jump: tool('[#section ', ']'),
  include: tool('[[include ', ']]', 'block', 'component:name'),
  imageCenter: image('='),
  imageLeft: image('f<'),
  imageRight: image('f>'),

  code: block('code'),
  css: block('module', '.section {\n  padding: 1rem;\n}', ' CSS'),
  html: block('html', t('articles.editor.html-sample')),
  inlineMath: tool('[[$ ', ' $]]', 'inline', 'x^2'),
  math: block('math', 'a^2 + b^2 = c^2'),
  footnote: tool('[[footnote]]', '[[/footnote]]'),
  footnotes: tool('[[footnoteblock]]', '', 'insert'),
  comment: tool('[!-- ', ' --]'),
}

export type Format = keyof typeof formats

export function formatSelection(text: string, start: number, end: number, kind: Format, placeholder: string) {
  const spec = formats[kind]
  let { before, after } = spec
  const selected = text.slice(start, end)
  const eol = text.includes('\r\n') ? '\r\n' : '\n'
  const newline = (str: string) => (eol === '\n' ? str : str.replace(/\r?\n/g, eol))
  const { mode } = spec

  // Expand indentation to the affected lines; a trailing newline must not indent the next line.
  if (mode === 'indent' || mode === 'outdent') {
    const first = start ? text.lastIndexOf('\n', start - 1) + 1 : 0
    const next = text.indexOf('\n', selected.endsWith('\n') ? end - 1 : end)
    const last = next < 0 ? text.length : next - (text[next - 1] === '\r' ? 1 : 0)
    const body = text.slice(first, last)
    const indent = mode === 'indent'
    const insert = indent ? ' ' + body.replace(/\n/g, '\n ') : body.replace(/^[ \t]/gm, '')
    const anchor = start === end ? Math.max(first, start + insert.length - body.length) : first
    return { start: first, end: last, insert, anchor, head: start === end ? anchor : first + insert.length }
  }

  const ownLine = mode !== 'inline'
  const leading = ownLine && start > 0 && text[start - 1] !== '\n' ? eol : ''
  // Standalone tags have no body. Keep any selected prose intact below them.
  if (mode === 'insert') {
    const following = text.slice(start)
    const trailing = following.startsWith(eol) ? '' : eol
    const insert = leading + before + trailing
    return { start, end: start, insert, anchor: start + insert.length, head: end + insert.length }
  }

  let body = selected || spec.sample || placeholder
  // Treat a selected URL as a target instead of a label; select the editable label afterwards.
  if ((kind === 'external' || kind === 'newWindow') && /^https?:\/\/[^\s\]]+$/i.test(selected)) {
    before = (kind === 'external' ? '[' : '[*') + selected + ' '
    body = placeholder
  }
  const endsInBreak = selected.endsWith('\n') && mode === 'block'
  if (endsInBreak) body = body.slice(0, body.endsWith('\r\n') ? -2 : -1)
  if (kind === 'table') body = body.replace(/\r?\n/g, formats.table.after + '\n|| ')
  if (mode === 'lines') body = body.replace(/\r?\n(?=.)/g, '\n' + before)
  const leadingBody = newline(leading + before)
  const inner = newline(body)
  const trailing = endsInBreak || (ownLine && end < text.length && !text.startsWith(eol, end) && (after || !inner.endsWith(eol))) ? eol : ''
  const insert = leadingBody + inner + newline(after) + trailing
  const anchor = start + leadingBody.length
  return { start, end, insert, anchor, head: anchor + inner.length }
}
