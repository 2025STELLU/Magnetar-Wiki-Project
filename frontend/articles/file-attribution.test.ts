// From frontend/: npx ts-node -O '{"module":"CommonJS","jsx":"react","esModuleInterop":true}' articles/file-attribution.test.ts
import { strict as assert } from 'assert'
import { createElement } from 'react'
import { renderToStaticMarkup } from 'react-dom/server'
import { AttachmentAttribution, prepareFileAttribution } from './file-attribution'

assert.deepEqual(prepareFileAttribution({ creator: '   ' }), { valid: true })
assert.deepEqual(prepareFileAttribution({ creator: '  \u7f72\u540d ' }), { valid: true, data: { creator: '\u7f72\u540d' } })
assert.equal(prepareFileAttribution({ license: 'custom' }).valid, false)
assert.equal(prepareFileAttribution({ sourceUrl: 'https://user@example.invalid/path' }).valid, false)
assert.equal(prepareFileAttribution({ source: '\u5b57'.repeat(1800) }).valid, false)
assert.equal(prepareFileAttribution({ license: 'custom', licenseUrl: 'https://source.invalid/terms' }).valid, true)

const escaped = renderToStaticMarkup(createElement(AttachmentAttribution, {
  data: { creator: '<img onerror=test>', source: '<script>test</script>', sourceUrl: 'javascript:alert(1)' },
}))
assert.match(escaped, /&lt;img onerror=test&gt;|&lt;script&gt;test&lt;\/script&gt;/)
assert.doesNotMatch(escaped, /<img|<script|javascript:|<a\s|CC-BY/)
const safe = renderToStaticMarkup(createElement(AttachmentAttribution, {
  data: { license: 'custom', licenseUrl: 'https://source.invalid/terms' },
}))
assert.match(safe, /href="https:\/\/source\.invalid\/terms"/)
assert.match(safe, /rel="noopener noreferrer"/)
assert.equal(renderToStaticMarkup(createElement(AttachmentAttribution, { data: {} })), '')
