// Run after installing the existing frontend dependencies:
// node tools/acceptance/editor-markup.cjs
const assert = require('node:assert/strict')
const { createRequire } = require('node:module')
const path = require('node:path')
const frontend = path.resolve(__dirname, '../../frontend')
const esbuild = createRequire(path.join(frontend, 'package.json'))('esbuild')
const compiled = esbuild.buildSync({
  absWorkingDir: frontend,
  entryPoints: ['articles/markup.ts'],
  tsconfig: 'tsconfig.json',
  format: 'cjs',
  platform: 'node',
  bundle: true,
  write: false,
})
const target = { exports: {} }
new Function('module', 'exports', compiled.outputFiles[0].text)(target, target.exports)
const { formatSelection, formats } = target.exports

function apply(kind, text, start = 0, end = text.length) {
  const edit = formatSelection(text, start, end, kind, 'sample')
  const output = text.slice(0, edit.start) + edit.insert + text.slice(edit.end)
  assert.ok(edit.start >= 0 && edit.start <= edit.end && edit.end <= text.length, kind + ': source offsets')
  assert.ok(edit.anchor >= 0 && edit.anchor <= edit.head && edit.head <= output.length, kind + ': selection offsets')
  return [output, output.slice(edit.anchor, edit.head)]
}

for (const kind of Object.keys(formats)) {
  apply(kind, '')
  apply(kind, 'A🌊B', 1, 3)
  apply(kind, 'a\r\nb\r\nc', 0, 6)
}
assert.deepEqual(apply('bold', 'A🌊B', 1, 3), ['A**🌊**B', '🌊'])
assert.deepEqual(apply('underline', '', 0, 0), ['__sample__', 'sample'])
assert.deepEqual(apply('anchor', 'section'), ['[[# section]]', 'section'])
assert.deepEqual(apply('external', 'https://example.org/'), ['[https://example.org/ sample]', 'sample'])
assert.deepEqual(apply('toc', 'body'), ['[[toc]]\nbody', 'body'])
assert.deepEqual(apply('code', 'one\r\ntwo\r\nrest', 0, 10), ['[[code]]\r\none\r\ntwo\r\n[[/code]]\r\nrest', 'one\r\ntwo'])
assert.deepEqual(apply('quote', 'one\ntwo\nrest', 0, 8), ['> one\n> two\nrest', 'one\n> two\n'])
assert.deepEqual(apply('numbered', 'one\ntwo'), ['# one\n# two', 'one\n# two'])
assert.deepEqual(apply('indent', 'one\r\ntwo\r\nrest', 0, 10), [' one\r\n two\r\nrest', ' one\r\n two'])
assert.deepEqual(apply('outdent', ' one\n\ttwo\nrest', 0, 10), ['one\ntwo\nrest', 'one\ntwo'])
assert.deepEqual(apply('indent', '\nrest', 0, 0), [' \nrest', ''])
assert.deepEqual(apply('center', 'beforeafter', 6, 6), ['before\n[[=]]\nsample\n[[/=]]\nafter', 'sample'])
assert.ok(apply('table', 'one\ntwo\nrest', 0, 8)[0].includes('|| two ||'))
assert.deepEqual(apply('code', '星🌊\nrest\r\n', 0, 4), ['[[code]]\r\n星🌊\r\n[[/code]]\r\nrest\r\n', '星🌊'])
console.log('PASS', Object.keys(formats).length, 'editor operations, source preservation, UTF-16 selections and CRLF')
