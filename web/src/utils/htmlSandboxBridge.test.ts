import test from 'node:test'
import assert from 'node:assert/strict'
import { injectSandboxCsp } from './htmlSandboxBridge.ts'

test('injectSandboxCsp emits syntactically valid bridge script closed before last </body>', () => {
  const sample = '<!doctype html><html><head><title>x</title></head><body><script>const x = "</body>";</script><p>Hello 预览</p></body></html>'
  const out = injectSandboxCsp(sample, 'tok-123')

  const match = out.match(/<script data-lp-search>([\s\S]*?)<\/script>/)
  assert.ok(match, 'bridge script tag should be properly opened and closed')
  // Validate JavaScript syntax strictly
  assert.doesNotThrow(() => new Function(match[1]))

  // Ensure bridge was placed before the final </body>, not inside the inline JS string
  const finalBodyIdx = out.lastIndexOf('</body>')
  const bridgeIdx = out.indexOf('<script data-lp-search>')
  assert.ok(bridgeIdx > out.indexOf('<p>Hello 预览</p>') && bridgeIdx < finalBodyIdx)
})
