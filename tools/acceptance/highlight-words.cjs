// Run after installing frontend dependencies: node tools/acceptance/highlight-words.cjs
const assert = require('node:assert/strict')
const { createRequire } = require('node:module')
const path = require('node:path')
const frontend = path.resolve(__dirname, '../../frontend')
const requireFrontend = createRequire(path.join(frontend, 'package.json'))
const esbuild = requireFrontend('esbuild')
const React = requireFrontend('react')
const built = esbuild.buildSync({
  absWorkingDir: frontend,
  entryPoints: ['util/highlight-words.tsx'],
  tsconfig: 'tsconfig.json',
  format: 'cjs',
  platform: 'node',
  bundle: true,
  write: false,
  external: ['react'],
})
const target = { exports: {} }
new Function('module', 'exports', 'require', built.outputFiles[0].text)(target, target.exports, requireFrontend)
const { highlightWords } = target.exports

function render(node) {
  if (typeof node === 'string' || typeof node === 'number') return String(node)
  if (Array.isArray(node)) return node.map(render).join('')
  if (!React.isValidElement(node)) return ''
  const children = render(node.props.children)
  return node.type === 'span' ? `<span class="${node.props.className}">${children}</span>` : children
}
function expect(text, words, html) {
  assert.equal(render(highlightWords(text, words)), html)
}

expect('nothing', ['', ''], 'nothing') // Empty words must never enter the search loop.
expect('alphabet', ['alphabet', 'alpha'], '<span class="highlight">alphabet</span>') // Containment keeps the full range.
expect('banana', ['banana', 'ana'], '<span class="highlight">banana</span>') // Partial overlaps merge without shrinking.
expect('xİy', ['y'], 'xİ<span class="highlight">y</span>') // Lowercase expansion must not shift source offsets.
expect('İ', ['i'], 'İ') // Do not highlight only half of an expanded character.
expect('İx', ['i̇x'], '<span class="highlight">İx</span>')
expect('😀A', ['a'], '😀<span class="highlight">A</span>') // Surrogate pairs retain UTF-16 source boundaries.
expect('ΟΣ', ['ος'], '<span class="highlight">ΟΣ</span>') // Whole-string lowercase retains contextual final sigma.
console.log('PASS highlight words: empty terms, contained ranges, case-fold offsets and Unicode boundaries')
