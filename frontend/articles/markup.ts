// Offsets use UTF-16 to match textarea and Monaco selection APIs.
export const formats = {
  bold: ['**', '**'],
  italic: ['//', '//'],
  underline: ['__', '__'],
  strike: ['--', '--'],
  link: ['[[[', ']]]'],
  heading: ['++ ', ''],
  list: ['* ', ''],
  numbered: ['# ', ''],
  quote: ['> ', ''],
  code: ['[[code]]\n', '\n[[/code]]'],
} as const

export type Format = keyof typeof formats

export function formatSelection(text: string, start: number, end: number, kind: Format, placeholder: string) {
  const [prefix, suffix] = formats[kind]
  const block = !suffix || kind === 'code'
  const selected = text.slice(start, end)
  const leading = block && start && text[start - 1] !== '\n' ? '\n' : ''
  const trailing = block && end < text.length && text[end] !== '\n' && (kind === 'code' || !selected.endsWith('\n')) ? '\n' : ''
  const body = selected || placeholder
  const inner = !suffix ? body.replace(/\n(?=.)/g, '\n' + prefix) : body
  const insert = leading + prefix + inner + suffix + trailing
  const anchor = start + leading.length + prefix.length
  return { insert, anchor, head: anchor + inner.length }
}
