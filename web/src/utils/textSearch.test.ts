import test from 'node:test'
import assert from 'node:assert/strict'
import { findTextMatches } from './textSearch.ts'

test('case sensitivity and basic matching', () => {
  const text = 'Alpha beta ALPHA Beta'
  const ci = findTextMatches(text, {
    query: 'alpha',
    highlightAll: true,
    caseSensitive: false,
    matchDiacritics: false,
    wholeWord: false,
  })
  assert.deepEqual(
    ci.map((m) => text.slice(m.start, m.end)),
    ['Alpha', 'ALPHA']
  )

  const cs = findTextMatches(text, {
    query: 'ALPHA',
    highlightAll: true,
    caseSensitive: true,
    matchDiacritics: false,
    wholeWord: false,
  })
  assert.deepEqual(
    cs.map((m) => text.slice(m.start, m.end)),
    ['ALPHA']
  )
})

test('diacritics matching maps back to exact UTF-16 offsets', () => {
  const text = 'Visit Café and naive résumé vs resume'
  const ignoreAccents = findTextMatches(text, {
    query: 'resume',
    highlightAll: true,
    caseSensitive: false,
    matchDiacritics: false,
    wholeWord: false,
  })
  assert.deepEqual(
    ignoreAccents.map((m) => text.slice(m.start, m.end)),
    ['résumé', 'resume']
  )

  const strictAccents = findTextMatches(text, {
    query: 'resume',
    highlightAll: true,
    caseSensitive: false,
    matchDiacritics: true,
    wholeWord: false,
  })
  assert.deepEqual(
    strictAccents.map((m) => text.slice(m.start, m.end)),
    ['resume']
  )

  // Decomposed combining mark in source text
  const decomposed = 'e\u0301cole & école'
  const decMatches = findTextMatches(decomposed, {
    query: 'ecole',
    highlightAll: true,
    caseSensitive: false,
    matchDiacritics: false,
    wholeWord: false,
  })
  assert.equal(decMatches.length, 2)
  assert.equal(decomposed.slice(decMatches[0].start, decMatches[0].end), 'e\u0301cole')
})

test('wholeWord boundary for Latin and CJK text', () => {
  const text = 'cat concatenate cat123 AI智能体时代 智能体'
  const latin = findTextMatches(text, {
    query: 'cat',
    highlightAll: true,
    caseSensitive: false,
    matchDiacritics: false,
    wholeWord: true,
  })
  assert.deepEqual(
    latin.map((m) => text.slice(m.start, m.end)),
    ['cat']
  )

  const cjk = findTextMatches(text, {
    query: '智能体',
    highlightAll: true,
    caseSensitive: false,
    matchDiacritics: false,
    wholeWord: true,
  })
  assert.deepEqual(
    cjk.map((m) => text.slice(m.start, m.end)),
    ['智能体', '智能体']
  )
})
