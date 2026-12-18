import type { SearchOptions } from '@/types/search'
import { findTextMatches } from './textSearch'

const BLOCK_TAGS = new Set([
  'ADDRESS',
  'ARTICLE',
  'ASIDE',
  'BLOCKQUOTE',
  'CAPTION',
  'DD',
  'DIV',
  'DL',
  'DT',
  'FIGCAPTION',
  'FIGURE',
  'FOOTER',
  'H1',
  'H2',
  'H3',
  'H4',
  'H5',
  'H6',
  'HEADER',
  'LI',
  'MAIN',
  'NAV',
  'OL',
  'P',
  'PRE',
  'SECTION',
  'TABLE',
  'TD',
  'TH',
  'TR',
  'UL',
])

const SKIP_TAGS = new Set(['SCRIPT', 'STYLE', 'NOSCRIPT', 'TEXTAREA', 'INPUT', 'SELECT', 'OPTION'])

interface TextNodeSegment {
  node: Text
  blockStart: number
  blockEnd: number
}

interface DomBlock {
  text: string
  segments: TextNodeSegment[]
}

export interface DomHighlightHandle {
  total: number
  scrollToMatch: (zeroBasedIndex: number) => void
  updateActive: (zeroBasedIndex: number, highlightAll: boolean) => void
  clear: () => void
}

function findBlockHost(node: Text, root: HTMLElement): HTMLElement {
  let curr: HTMLElement | null = node.parentElement
  while (curr && curr !== root) {
    if (curr.classList.contains('line') || BLOCK_TAGS.has(curr.tagName)) {
      return curr
    }
    curr = curr.parentElement
  }
  return root
}

function shouldIgnoreTextNode(node: Text, root: HTMLElement): boolean {
  let curr: HTMLElement | null = node.parentElement
  while (curr && curr !== root) {
    if (SKIP_TAGS.has(curr.tagName) || curr.hasAttribute('data-search-ignore')) {
      return true
    }
    curr = curr.parentElement
  }
  return false
}

function collectDomBlocks(root: HTMLElement): DomBlock[] {
  const walker = document.createTreeWalker(root, NodeFilter.SHOW_TEXT)
  const blockMap = new Map<HTMLElement, Text[]>()

  for (let n = walker.nextNode(); n; n = walker.nextNode()) {
    const txt = n as Text
    if (!txt.nodeValue || shouldIgnoreTextNode(txt, root)) continue
    const host = findBlockHost(txt, root)
    let arr = blockMap.get(host)
    if (!arr) {
      arr = []
      blockMap.set(host, arr)
    }
    arr.push(txt)
  }

  const blocks: DomBlock[] = []
  for (const nodes of blockMap.values()) {
    let text = ''
    const segments: TextNodeSegment[] = []
    for (const node of nodes) {
      const val = node.nodeValue || ''
      if (!val) continue
      const start = text.length
      text += val
      segments.push({ node, blockStart: start, blockEnd: text.length })
    }
    if (text) {
      blocks.push({ text, segments })
    }
  }
  return blocks
}

function locateInSegments(
  segments: TextNodeSegment[],
  offset: number,
  isEnd: boolean
): { node: Text; offset: number } | null {
  for (const seg of segments) {
    if (isEnd ? offset <= seg.blockEnd : offset < seg.blockEnd) {
      const local = Math.max(0, Math.min(seg.node.length, offset - seg.blockStart))
      return { node: seg.node, offset: local }
    }
  }
  const last = segments[segments.length - 1]
  if (!last) return null
  return { node: last.node, offset: last.node.length }
}

export function supportsCssHighlights(): boolean {
  return typeof CSS !== 'undefined' && 'highlights' in CSS && typeof Highlight !== 'undefined'
}

export function clearCssHighlights() {
  if (!supportsCssHighlights()) return
  CSS.highlights.delete('lp-search-all')
  CSS.highlights.delete('lp-search-active')
}

function clearMarkFallback(root: HTMLElement) {
  const marks = root.querySelectorAll('mark[data-lp-hl]')
  if (marks.length === 0) return
  const parents = new Set<Node>()
  marks.forEach((mark) => {
    const parent = mark.parentNode
    if (!parent) return
    parents.add(parent)
    parent.replaceChild(document.createTextNode(mark.textContent || ''), mark)
  })
  for (const p of parents) {
    p.normalize()
  }
}

export function scrollRangeIntoContainer(range: Range, scrollHost?: HTMLElement | null) {
  const rect = range.getBoundingClientRect()
  if (rect.width === 0 && rect.height === 0) {
    const el = range.startContainer.parentElement
    el?.scrollIntoView({ block: 'center', behavior: 'smooth' })
    return
  }
  if (!scrollHost) {
    const el = range.startContainer.parentElement
    el?.scrollIntoView({ block: 'center', behavior: 'smooth' })
    return
  }
  const hostRect = scrollHost.getBoundingClientRect()
  const nextTop = scrollHost.scrollTop + (rect.top - hostRect.top) - hostRect.height * 0.38
  const nextLeft = scrollHost.scrollLeft + (rect.left - hostRect.left) - hostRect.width * 0.3
  scrollHost.scrollTo({
    top: Math.max(0, nextTop),
    left: Math.max(0, nextLeft),
    behavior: 'smooth',
  })
}

export function applyDomSearchHighlight(
  root: HTMLElement,
  options: SearchOptions,
  scrollHost?: HTMLElement | null
): DomHighlightHandle {
  clearCssHighlights()
  clearMarkFallback(root)

  const query = options.query
  if (!query) {
    return {
      total: 0,
      scrollToMatch: () => {},
      updateActive: () => {},
      clear: () => {
        clearCssHighlights()
        clearMarkFallback(root)
      },
    }
  }

  const blocks = collectDomBlocks(root)
  const ranges: Range[] = []

  for (const block of blocks) {
    const matches = findTextMatches(block.text, options)
    for (const m of matches) {
      const startPos = locateInSegments(block.segments, m.start, false)
      const endPos = locateInSegments(block.segments, m.end, true)
      if (!startPos || !endPos) continue
      const range = document.createRange()
      range.setStart(startPos.node, startPos.offset)
      range.setEnd(endPos.node, endPos.offset)
      ranges.push(range)
    }
  }

  if (supportsCssHighlights()) {
    const renderHighlights = (activeIdx: number, highlightAll: boolean) => {
      CSS.highlights.delete('lp-search-all')
      CSS.highlights.delete('lp-search-active')
      if (ranges.length === 0) return

      if (highlightAll) {
        const allHl = new Highlight(...ranges)
        allHl.priority = 0
        CSS.highlights.set('lp-search-all', allHl)
      }
      if (activeIdx >= 0 && activeIdx < ranges.length) {
        const activeHl = new Highlight(ranges[activeIdx])
        activeHl.priority = 1
        CSS.highlights.set('lp-search-active', activeHl)
      }
    }

    renderHighlights(0, options.highlightAll)

    return {
      total: ranges.length,
      updateActive(zeroBasedIndex: number, highlightAll: boolean) {
        renderHighlights(zeroBasedIndex, highlightAll)
      },
      scrollToMatch(zeroBasedIndex: number) {
        const target = ranges[zeroBasedIndex]
        if (target) scrollRangeIntoContainer(target, scrollHost)
      },
      clear() {
        clearCssHighlights()
      },
    }
  }

  // Fallback for older browsers without CSS Custom Highlight API: wrap matches safely in <mark>
  const markGroups: HTMLElement[][] = []
  interface NodeSlice {
    node: Text
    start: number
    end: number
    matchIdx: number
  }
  const perNodeSlices = new Map<Text, NodeSlice[]>()

  ranges.forEach((range, matchIdx) => {
    const common = range.commonAncestorContainer
    if (common.nodeType === Node.TEXT_NODE) {
      const txt = common as Text
      const arr = perNodeSlices.get(txt) || []
      arr.push({ node: txt, start: range.startOffset, end: range.endOffset, matchIdx })
      perNodeSlices.set(txt, arr)
      return
    }
    const w = document.createTreeWalker(common, NodeFilter.SHOW_TEXT)
    for (let n = w.nextNode(); n; n = w.nextNode()) {
      const txt = n as Text
      if (!range.intersectsNode(txt)) continue
      const start = txt === range.startContainer ? range.startOffset : 0
      const end = txt === range.endContainer ? range.endOffset : txt.length
      if (end > start) {
        const arr = perNodeSlices.get(txt) || []
        arr.push({ node: txt, start, end, matchIdx })
        perNodeSlices.set(txt, arr)
      }
    }
  })

  for (const [txtNode, slices] of perNodeSlices.entries()) {
    const raw = txtNode.nodeValue || ''
    slices.sort((a, b) => a.start - b.start)
    const frag = document.createDocumentFragment()
    let cursor = 0
    for (const s of slices) {
      if (s.start < cursor) continue
      if (s.start > cursor) {
        frag.append(raw.slice(cursor, s.start))
      }
      const mark = document.createElement('mark')
      mark.className = 'lp-hl-mark'
      mark.setAttribute('data-lp-hl', String(s.matchIdx))
      mark.textContent = raw.slice(s.start, s.end)
      frag.append(mark)
      if (!markGroups[s.matchIdx]) markGroups[s.matchIdx] = []
      markGroups[s.matchIdx].push(mark)
      cursor = s.end
    }
    if (cursor < raw.length) {
      frag.append(raw.slice(cursor))
    }
    txtNode.replaceWith(frag)
  }

  const updateMarkClasses = (activeIdx: number, highlightAll: boolean) => {
    markGroups.forEach((group, idx) => {
      const isActive = idx === activeIdx
      for (const el of group) {
        el.classList.toggle('lp-hl-mark-active', isActive)
        el.style.backgroundColor = !highlightAll && !isActive ? 'transparent' : ''
        el.style.color = !highlightAll && !isActive ? 'inherit' : ''
      }
    })
  }

  updateMarkClasses(0, options.highlightAll)

  return {
    total: ranges.length,
    updateActive: updateMarkClasses,
    scrollToMatch(zeroBasedIndex: number) {
      const firstMark = markGroups[zeroBasedIndex]?.[0]
      if (!firstMark) return
      if (scrollHost) {
        const rect = firstMark.getBoundingClientRect()
        const hostRect = scrollHost.getBoundingClientRect()
        const nextTop = scrollHost.scrollTop + (rect.top - hostRect.top) - hostRect.height * 0.38
        scrollHost.scrollTo({ top: Math.max(0, nextTop), behavior: 'smooth' })
      } else {
        firstMark.scrollIntoView({ block: 'center', behavior: 'smooth' })
      }
    },
    clear() {
      clearMarkFallback(root)
    },
  }
}
