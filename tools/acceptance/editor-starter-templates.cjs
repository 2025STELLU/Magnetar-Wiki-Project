// Run after installing the existing frontend dependencies:
// node tools/acceptance/editor-starter-templates.cjs
const assert = require('node:assert/strict')
const { createRequire } = require('node:module')
const path = require('node:path')
const frontend = path.resolve(__dirname, '../../frontend')
const esbuild = createRequire(path.join(frontend, 'package.json'))('esbuild')
const compiled = esbuild.buildSync({
  absWorkingDir: frontend,
  entryPoints: ['articles/starter-template.ts'],
  tsconfig: 'tsconfig.json',
  format: 'cjs',
  platform: 'node',
  bundle: true,
  write: false,
})
const target = { exports: {} }
new Function('module', 'exports', compiled.outputFiles[0].text)(target, target.exports)
const { canApplyStarter, needsStarterPreview, starterSource, starterTemplates } = target.exports
const en = require(path.join(frontend, 'locales/en.json'))
const zhHans = require(path.join(frontend, 'locales/zh-hans.json'))

assert.deepEqual(starterTemplates.map(x => x.id), ['person', 'place', 'archive'])
const empty = { title: 'page title', source: '' }
assert.equal(canApplyStarter(true, empty), true)
assert.equal(canApplyStarter(false, empty), false)
for (const source of [' ', '\n', '+ exact raw FTML\r\n']) {
  assert.equal(canApplyStarter(true, { ...empty, source }), false, 'do not replace any existing typed source')
}
for (const catalog of [en, zhHans]) {
  for (const { id } of starterTemplates) {
    const source = starterSource(id, key => {
      assert.ok(Object.hasOwn(catalog, key), 'localized source heading ' + key)
      return catalog[key]
    })
    assert.match(source, /^\+ [^+\n<>\[\]]+\n\n\+ [^+\n<>\[\]]+\n\n\+ [^+\n<>\[\]]+\n$/u)
  }
}
assert.equal(starterSource('unknown', key => key), undefined)
const source = starterSource('person', key => zhHans[key])
assert.equal(source, '+ 概览\n\n+ 历史\n\n+ 关系\n')
const draft = { ...empty, source }
assert.equal(needsStarterPreview(null, draft, null), false, 'plain editing has no new preview requirement')
assert.equal(needsStarterPreview(source, draft, null), true)
assert.equal(needsStarterPreview(source, draft, { ...draft }), false, 'a preview of the exact draft suffices')
assert.equal(needsStarterPreview(source, { ...draft, title: 'new title' }, draft), true)
assert.equal(needsStarterPreview(source, { ...draft, source: source + 'My raw text' }, draft), true)
assert.equal(needsStarterPreview(source, empty, null), false, 'clearing the template restores the blank flow')
console.log('PASS: built-in starter markup, both locales, exact-draft preview gate, no overwrite of plain or nonempty drafts')
