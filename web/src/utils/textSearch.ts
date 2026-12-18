import type { SearchOptions } from '@/types/search'

export interface TextMatch {
  start: number
  end: number
}

const COMBINING_MARKS_RE = /\p{M}+/gu
const WORD_CHAR_RE = /[\p{L}\p{N}_]/u
const NON_SPACED_SCRIPT_RE = /[\p{Script=Han}\p{Script=Hiragana}\p{Script=Katakana}\p{Script=Hangul}]/u

interface NormalizedMapping {
  normalized: string
  toOrigStart: number[]
  toOrigEnd: number[]
}

function normalizeUnit(unit: string, caseSensitive: boolean, matchDiacritics: boolean): string {
  let out = matchDiacritics ? unit : unit.normalize('NFD').replace(COMBINING_MARKS_RE, '')
  if (!caseSensitive) {
    out = out.toLowerCase()
  }
  return out
}

export function buildNormalizedMapping(
  raw: string,
  caseSensitive: boolean,
  matchDiacritics: boolean
): NormalizedMapping {
  if (caseSensitive && matchDiacritics) {
    const len = raw.length
    const toOrigStart = new Array<number>(len)
    const toOrigEnd = new Array<number>(len)
    for (let i = 0; i < len; i++) {
      toOrigStart[i] = i
      toOrigEnd[i] = i + 1
    }
    return { normalized: raw, toOrigStart, toOrigEnd }
  }

  let normalized = ''
  const toOrigStart: number[] = []
  const toOrigEnd: number[] = []

  for (let i = 0; i < raw.length; ) {
    const cp = raw.codePointAt(i)!
    const step = cp > 0xffff ? 2 : 1
    const origSlice = raw.slice(i, i + step)
    const normSlice = normalizeUnit(origSlice, caseSensitive, matchDiacritics)
    if (normSlice.length > 0) {
      for (let j = 0; j < normSlice.length; j++) {
        toOrigStart.push(i)
        toOrigEnd.push(i + step)
      }
      normalized += normSlice
    }
    i += step
  }

  return { normalized, toOrigStart, toOrigEnd }
}

export function normalizeSearchQuery(
  query: string,
  caseSensitive: boolean,
  matchDiacritics: boolean
): string {
  if (!query) return ''
  let out = ''
  for (let i = 0; i < query.length; ) {
    const cp = query.codePointAt(i)!
    const step = cp > 0xffff ? 2 : 1
    out += normalizeUnit(query.slice(i, i + step), caseSensitive, matchDiacritics)
    i += step
  }
  return out
}

function prevCodePointChar(text: string, index: number): string {
  if (index <= 0) return ''
  const prev = text.charCodeAt(index - 1)
  if (prev >= 0xdc00 && prev <= 0xdfff && index >= 2) {
    const hi = text.charCodeAt(index - 2)
    if (hi >= 0xd800 && hi <= 0xdbff) {
      return text.slice(index - 2, index)
    }
  }
  return text[index - 1]
}

function nextCodePointChar(text: string, index: number): string {
  if (index >= text.length) return ''
  const cp = text.codePointAt(index)!
  return String.fromCodePoint(cp)
}

function firstCodePointChar(text: string, start: number): string {
  if (start >= text.length) return ''
  return String.fromCodePoint(text.codePointAt(start)!)
}

function lastCodePointChar(text: string, end: number): string {
  return prevCodePointChar(text, end)
}

function isWholeWordBoundary(raw: string, origStart: number, origEnd: number): boolean {
  const left = prevCodePointChar(raw, origStart)
  if (left && WORD_CHAR_RE.test(left)) {
    const firstMatch = firstCodePointChar(raw, origStart)
    if (!NON_SPACED_SCRIPT_RE.test(left) && !NON_SPACED_SCRIPT_RE.test(firstMatch)) {
      return false
    }
  }

  const right = nextCodePointChar(raw, origEnd)
  if (right && WORD_CHAR_RE.test(right)) {
    const lastMatch = lastCodePointChar(raw, origEnd)
    if (!NON_SPACED_SCRIPT_RE.test(right) && !NON_SPACED_SCRIPT_RE.test(lastMatch)) {
      return false
    }
  }

  return true
}

export function findTextMatches(rawText: string, options: SearchOptions): TextMatch[] {
  const rawQuery = options.query
  if (!rawText || !rawQuery) return []

  const normQuery = normalizeSearchQuery(rawQuery, options.caseSensitive, options.matchDiacritics)
  if (!normQuery) return []

  const { normalized, toOrigStart, toOrigEnd } = buildNormalizedMapping(
    rawText,
    options.caseSensitive,
    options.matchDiacritics
  )
  if (!normalized) return []

  const matches: TextMatch[] = []
  let searchFrom = 0
  while (searchFrom <= normalized.length - normQuery.length) {
    const idx = normalized.indexOf(normQuery, searchFrom)
    if (idx === -1) break

    const origStart = toOrigStart[idx]
    const origEnd = toOrigEnd[idx + normQuery.length - 1]
    if (origStart !== undefined && origEnd !== undefined && origEnd > origStart) {
      if (!options.wholeWord || isWholeWordBoundary(rawText, origStart, origEnd)) {
        matches.push({ start: origStart, end: origEnd })
        searchFrom = idx + Math.max(1, normQuery.length)
        continue
      }
    }
    searchFrom = idx + 1
  }

  return matches
}
