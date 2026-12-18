<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import * as pdfjsLib from 'pdfjs-dist'
import pdfWorkerUrl from 'pdfjs-dist/build/pdf.worker.min.mjs?url'
import {
  ZoomIn,
  ZoomOut,
  ChevronLeft,
  ChevronRight,
  Lock,
  PanelLeft,
  ListTree,
  LayoutGrid,
  Maximize2,
  Search,
} from 'lucide-vue-next'
import {
  fetchOcrStatus,
  fetchPublicConfig,
  getPdfFileUrl,
  getRawFileUrl,
  startOcrJob,
  type FileMeta,
  type OCRPageResult,
} from '@/api/client'
import type { SearchOptions, SearchStatus } from '@/types/search'
import { findTextMatches } from '@/utils/textSearch'
import PdfOutlineNode, { type PdfOutlineEntry } from './PdfOutlineNode.vue'

function resolvePdfAssetUrl(relativePath: string): string {
  return typeof document !== 'undefined' ? new URL(relativePath, document.baseURI).href : relativePath
}

pdfjsLib.GlobalWorkerOptions.workerSrc = resolvePdfAssetUrl(pdfWorkerUrl)

const props = defineProps<{
  meta: FileMeta
  singlePage?: boolean
  usePdfEndpoint?: boolean
  searchOptions?: SearchOptions
  searchActive?: boolean
}>()

const emit = defineEmits<{
  (e: 'search-status', status: SearchStatus): void
}>()

const RANGE_CHUNK_SIZE = 256 * 1024 // 256KB chunks: minimizes round-trips without downloading whole file
const THUMB_WIDTH = 148
const RENDER_BUFFER_BEFORE = 1
const RENDER_BUFFER_AFTER = 2
const KEEP_RADIUS = 4

const loading = ref(true)
const loadingHint = ref('')
const errorMsg = ref('')
const needPassword = ref(false)
const passwordInput = ref('')

const totalPages = ref(0)
const currentPage = ref(1)
const pageInput = ref('1')
const scale = ref(1.2)
const fitWidth = ref(false)

const sidebarOpen = ref(typeof window !== 'undefined' ? window.innerWidth >= 900 : true)
const sidebarTab = ref<'outline' | 'thumbs'>('thumbs')
const outlineItems = ref<PdfOutlineEntry[]>([])
const outlineFilter = ref('')
const outlineLoading = ref(false)

const basePageWidth = ref(595)
const basePageHeight = ref(842)
const pageSizes = ref<Record<number, { width: number; height: number }>>({})

const viewerRef = ref<HTMLElement | null>(null)
const thumbsScrollRef = ref<HTMLElement | null>(null)

const pageSlotRefs = new Map<number, HTMLElement>()
const pageCanvasRefs = new Map<number, HTMLCanvasElement>()
const pageTextLayerRefs = new Map<number, HTMLElement>()
const thumbCardRefs = new Map<number, HTMLElement>()
const thumbCanvasRefs = new Map<number, HTMLCanvasElement>()

interface PdfItemSpan {
  divIdx: number
  start: number
  end: number
}

interface PdfPageTextData {
  source: 'native' | 'ocr'
  rawText: string
  itemSpans: PdfItemSpan[]
  ocrPage?: OCRPageResult
}

interface PdfMatchItem {
  pageNum: number
  start: number
  end: number
  matchIdxOnPage: number
}

interface PdfHighlightBox {
  key: string
  leftPct: number
  topPct: number
  widthPct: number
  heightPct: number
  active: boolean
}

let pdfDoc: pdfjsLib.PDFDocumentProxy | null = null
let loadGeneration = 0
let activeMainRenderTasks = new Map<number, pdfjsLib.RenderTask>()
let activeTextLayers = new Map<number, pdfjsLib.TextLayer>()
let renderedMainPages = new Set<number>()
let activeThumbRenderTask: pdfjsLib.RenderTask | null = null
let renderedThumbPages = new Set<number>()
let pendingThumbQueue: number[] = []
let thumbWorkerRunning = false
let mainObserver: IntersectionObserver | null = null
let thumbObserver: IntersectionObserver | null = null
let visibleMainPages = new Set<number>()
let scrollEndFallbackTimer: number | null = null
let isProgrammaticScroll = false
let programmaticTimer: number | null = null
let resizeObserver: ResizeObserver | null = null

const pageTextCache = new Map<number, PdfPageTextData>()
const pageTextContentCache = new Map<number, any>()
const renderedHighlightBoxes = ref<Record<number, PdfHighlightBox[]>>({})
const allMatches = ref<PdfMatchItem[]>([])
const activeMatchIdx = ref(-1)
const indexingPages = ref(false)
const indexedPagesCount = ref(0)
const isScannedPdf = ref(false)
const ocrAvailable = ref(false)
const ocrStatus = ref<'idle' | 'running' | 'done' | 'error' | 'unavailable'>('idle')
const ocrCompletedPages = ref(0)
const ocrTotalPages = ref(0)
const ocrError = ref('')
let indexGeneration = 0
let ocrPollTimer: number | null = null
let ocrLastFetchedPage = 0
let ocrAutoStartedForGen = -1
let initialQueryJumped = false

const targetUrl = computed(() => {
  if (props.usePdfEndpoint || props.meta.mode === 'office_pdf') {
    return getPdfFileUrl(props.meta.id, {
      singlePage: props.singlePage,
      password: passwordInput.value || undefined,
    })
  }
  return getRawFileUrl(props.meta.id)
})

const pageNumbers = computed(() => {
  const n = totalPages.value
  if (n <= 0) return []
  return Array.from({ length: n }, (_, i) => i + 1)
})

const filteredOutline = computed(() => {
  const q = outlineFilter.value.trim().toLowerCase()
  if (!q) return outlineItems.value
  function filterTree(items: PdfOutlineEntry[]): PdfOutlineEntry[] {
    const out: PdfOutlineEntry[] = []
    for (const item of items) {
      const matchedChildren = filterTree(item.children)
      if (item.title.toLowerCase().includes(q) || matchedChildren.length > 0) {
        out.push({ ...item, children: matchedChildren })
      }
    }
    return out
  }
  return filterTree(outlineItems.value)
})

const hasOutline = computed(() => outlineItems.value.length > 0)

function yieldToMain(): Promise<void> {
  if (typeof window !== 'undefined' && 'scheduler' in window && typeof (window as any).scheduler?.yield === 'function') {
    return (window as any).scheduler.yield()
  }
  return new Promise((resolve) => setTimeout(resolve, 0))
}

function getPageDisplaySize(pageNum: number) {
  const raw = pageSizes.value[pageNum] || { width: basePageWidth.value, height: basePageHeight.value }
  return {
    width: Math.max(120, Math.floor(raw.width * scale.value)),
    height: Math.max(120, Math.floor(raw.height * scale.value)),
  }
}

function getThumbDisplaySize(pageNum: number) {
  const raw = pageSizes.value[pageNum] || { width: basePageWidth.value, height: basePageHeight.value }
  const ratio = raw.height / Math.max(1, raw.width)
  return {
    width: THUMB_WIDTH,
    height: Math.max(80, Math.round(THUMB_WIDTH * ratio)),
  }
}

function setPageSlotRef(pageNum: number, el: unknown) {
  if (el instanceof HTMLElement) {
    pageSlotRefs.set(pageNum, el)
    mainObserver?.observe(el)
  } else {
    const prev = pageSlotRefs.get(pageNum)
    if (prev) mainObserver?.unobserve(prev)
    pageSlotRefs.delete(pageNum)
  }
}

function setPageCanvasRef(pageNum: number, el: unknown) {
  if (el instanceof HTMLCanvasElement) {
    pageCanvasRefs.set(pageNum, el)
  } else {
    pageCanvasRefs.delete(pageNum)
  }
}

function setPageTextLayerRef(pageNum: number, el: unknown) {
  if (el instanceof HTMLElement) {
    pageTextLayerRefs.set(pageNum, el)
  } else {
    pageTextLayerRefs.delete(pageNum)
  }
}

function setThumbCardRef(pageNum: number, el: unknown) {
  if (el instanceof HTMLElement) {
    thumbCardRefs.set(pageNum, el)
    thumbObserver?.observe(el)
  } else {
    const prev = thumbCardRefs.get(pageNum)
    if (prev) thumbObserver?.unobserve(prev)
    thumbCardRefs.delete(pageNum)
  }
}

function setThumbCanvasRef(pageNum: number, el: unknown) {
  if (el instanceof HTMLCanvasElement) {
    thumbCanvasRefs.set(pageNum, el)
  } else {
    thumbCanvasRefs.delete(pageNum)
  }
}

function cancelAllMainRenders() {
  for (const task of activeMainRenderTasks.values()) {
    try {
      task.cancel()
    } catch {}
  }
  activeMainRenderTasks.clear()
}

function releaseMainCanvas(pageNum: number) {
  const task = activeMainRenderTasks.get(pageNum)
  if (task) {
    try {
      task.cancel()
    } catch {}
    activeMainRenderTasks.delete(pageNum)
  }
  const textLayer = activeTextLayers.get(pageNum)
  if (textLayer) {
    try {
      textLayer.cancel()
    } catch {}
    activeTextLayers.delete(pageNum)
  }
  const textLayerEl = pageTextLayerRefs.get(pageNum)
  if (textLayerEl) {
    textLayerEl.innerHTML = ''
  }
  const canvas = pageCanvasRefs.get(pageNum)
  if (canvas) {
    canvas.width = 0
    canvas.height = 0
  }
  renderedMainPages.delete(pageNum)
}

async function renderMainPage(pageNum: number, gen: number) {
  if (!pdfDoc || gen !== loadGeneration) return
  if (renderedMainPages.has(pageNum) || activeMainRenderTasks.has(pageNum)) return
  const canvas = pageCanvasRefs.get(pageNum)
  if (!canvas) return

  try {
    const page = await pdfDoc.getPage(pageNum)
    if (gen !== loadGeneration || !pdfDoc) return

    const baseViewport = page.getViewport({ scale: 1 })
    if (!pageSizes.value[pageNum]) {
      pageSizes.value = {
        ...pageSizes.value,
        [pageNum]: { width: baseViewport.width, height: baseViewport.height },
      }
    }

    const dpr = Math.min(window.devicePixelRatio || 1, 2)
    const viewport = page.getViewport({ scale: scale.value })
    const ctx = canvas.getContext('2d', { alpha: false })
    if (!ctx) return

    canvas.width = Math.floor(viewport.width * dpr)
    canvas.height = Math.floor(viewport.height * dpr)
    canvas.style.width = `${Math.floor(viewport.width)}px`
    canvas.style.height = `${Math.floor(viewport.height)}px`
    ctx.setTransform(dpr, 0, 0, dpr, 0, 0)
    ctx.fillStyle = '#ffffff'
    ctx.fillRect(0, 0, viewport.width, viewport.height)

    const task = page.render({ canvasContext: ctx, viewport, canvas })
    activeMainRenderTasks.set(pageNum, task)
    try {
      await task.promise
      if (gen === loadGeneration) {
        renderedMainPages.add(pageNum)
        void renderPageTextLayer(pageNum, page, viewport, gen)
      }
    } catch (err: any) {
      if (err?.name !== 'RenderingCancelledException') throw err
    } finally {
      if (activeMainRenderTasks.get(pageNum) === task) {
        activeMainRenderTasks.delete(pageNum)
      }
    }
  } catch (err: any) {
    if (err?.name !== 'RenderingCancelledException') {
      console.warn(`PDF page ${pageNum} render error:`, err)
    }
  }
}

function scheduleVisibleMainPages() {
  if (!pdfDoc || totalPages.value === 0) return
  const gen = loadGeneration
  const center = currentPage.value
  const minKeep = Math.max(1, center - KEEP_RADIUS)
  const maxKeep = Math.min(totalPages.value, center + KEEP_RADIUS)

  // Release far-away canvases to keep GPU/RAM low on 200+ page PDFs
  for (const rendered of Array.from(renderedMainPages)) {
    if (rendered < minKeep || rendered > maxKeep) {
      releaseMainCanvas(rendered)
    }
  }

  // Prioritize visible pages first, then small buffer around current page
  const priorityPages: number[] = []
  const seen = new Set<number>()
  const pushPage = (p: number) => {
    if (p >= 1 && p <= totalPages.value && !seen.has(p)) {
      seen.add(p)
      priorityPages.push(p)
    }
  }

  pushPage(center)
  for (const p of Array.from(visibleMainPages).sort((a, b) => Math.abs(a - center) - Math.abs(b - center))) {
    pushPage(p)
  }
  for (let p = center - RENDER_BUFFER_BEFORE; p <= center + RENDER_BUFFER_AFTER; p++) {
    pushPage(p)
  }

  for (const p of priorityPages) {
    void renderMainPage(p, gen)
  }
}

function enqueueThumb(pageNum: number) {
  if (renderedThumbPages.has(pageNum) || pendingThumbQueue.includes(pageNum)) return
  pendingThumbQueue.push(pageNum)
  void drainThumbQueue()
}

async function drainThumbQueue() {
  if (thumbWorkerRunning || !pdfDoc) return
  thumbWorkerRunning = true
  const gen = loadGeneration
  try {
    while (pendingThumbQueue.length > 0 && gen === loadGeneration && pdfDoc) {
      // Yield priority whenever main page canvases are actively rendering
      if (activeMainRenderTasks.size > 0) {
        await new Promise((r) => setTimeout(r, 80))
        continue
      }
      const pageNum = pendingThumbQueue.shift()!
      if (renderedThumbPages.has(pageNum)) continue
      const canvas = thumbCanvasRefs.get(pageNum)
      if (!canvas) continue

      try {
        const page = await pdfDoc.getPage(pageNum)
        if (gen !== loadGeneration || !pdfDoc) break
        const baseViewport = page.getViewport({ scale: 1 })
        const thumbScale = THUMB_WIDTH / Math.max(1, baseViewport.width)
        const viewport = page.getViewport({ scale: thumbScale })
        const ctx = canvas.getContext('2d', { alpha: false })
        if (!ctx) continue

        canvas.width = Math.floor(viewport.width)
        canvas.height = Math.floor(viewport.height)
        ctx.fillStyle = '#ffffff'
        ctx.fillRect(0, 0, viewport.width, viewport.height)

        activeThumbRenderTask = page.render({ canvasContext: ctx, viewport, canvas })
        await activeThumbRenderTask.promise
        if (gen === loadGeneration) {
          renderedThumbPages.add(pageNum)
        }
      } catch (err: any) {
        if (err?.name !== 'RenderingCancelledException') {
          console.warn(`Thumbnail ${pageNum} render skipped:`, err)
        }
      } finally {
        activeThumbRenderTask = null
      }
      await yieldToMain()
    }
  } finally {
    thumbWorkerRunning = false
  }
}

function setupObservers() {
  teardownObservers()
  if (viewerRef.value) {
    mainObserver = new IntersectionObserver(
      (entries) => {
        for (const entry of entries) {
          const p = Number((entry.target as HTMLElement).dataset.page)
          if (!p) continue
          if (entry.isIntersecting) {
            visibleMainPages.add(p)
          } else {
            visibleMainPages.delete(p)
          }
        }
        if (!isProgrammaticScroll && visibleMainPages.size > 0) {
          syncCurrentPageFromScroll()
        }
        scheduleVisibleMainPages()
      },
      { root: viewerRef.value, rootMargin: '400px 0px' }
    )
    for (const el of pageSlotRefs.values()) {
      mainObserver.observe(el)
    }
  }

  if (thumbsScrollRef.value) {
    thumbObserver = new IntersectionObserver(
      (entries) => {
        for (const entry of entries) {
          if (!entry.isIntersecting) continue
          const p = Number((entry.target as HTMLElement).dataset.thumbPage)
          if (p) enqueueThumb(p)
        }
      },
      { root: thumbsScrollRef.value, rootMargin: '240px 0px' }
    )
    for (const el of thumbCardRefs.values()) {
      thumbObserver.observe(el)
    }
  }
}

function teardownObservers() {
  mainObserver?.disconnect()
  mainObserver = null
  thumbObserver?.disconnect()
  thumbObserver = null
  visibleMainPages.clear()
}

function syncCurrentPageFromScroll() {
  const container = viewerRef.value
  if (!container || totalPages.value === 0) return
  const viewCenter = container.scrollTop + container.clientHeight * 0.35
  let bestPage = currentPage.value
  let bestDist = Infinity

  // Check visible pages first for O(1) lookup, fallback to all if needed
  const candidates = visibleMainPages.size > 0 ? Array.from(visibleMainPages) : pageNumbers.value
  for (const p of candidates) {
    const el = pageSlotRefs.get(p)
    if (!el) continue
    const mid = el.offsetTop + el.offsetHeight * 0.5
    const dist = Math.abs(mid - viewCenter)
    if (dist < bestDist) {
      bestDist = dist
      bestPage = p
    }
  }
  if (bestPage !== currentPage.value) {
    currentPage.value = bestPage
    pageInput.value = String(bestPage)
  }
}

const supportsScrollEnd = typeof window !== 'undefined' && 'onscrollend' in window

function handleViewerScroll() {
  // Lightweight scroll handler; defer heavy work until scrollend (with fallback timer)
  if (!supportsScrollEnd) {
    if (scrollEndFallbackTimer != null) clearTimeout(scrollEndFallbackTimer)
    scrollEndFallbackTimer = globalThis.setTimeout(() => {
      handleViewerScrollEnd()
    }, 110) as unknown as number
  }
}

function handleViewerScrollEnd() {
  if (!isProgrammaticScroll) {
    syncCurrentPageFromScroll()
  }
  scheduleVisibleMainPages()
  syncActiveThumbIntoView()
}

function scrollSlotToViewerTop(slot: HTMLElement) {
  const container = viewerRef.value
  if (!container) return
  const slotRect = slot.getBoundingClientRect()
  const cRect = container.getBoundingClientRect()
  const targetTop = container.scrollTop + (slotRect.top - cRect.top) - 16
  container.scrollTo({ top: Math.max(0, targetTop), behavior: 'auto' })
}

function syncActiveThumbIntoView() {
  if (!sidebarOpen.value || sidebarTab.value !== 'thumbs') return
  const card = thumbCardRefs.get(currentPage.value)
  const container = thumbsScrollRef.value
  if (!card || !container) return
  const cardRect = card.getBoundingClientRect()
  const cRect = container.getBoundingClientRect()
  if (cardRect.top < cRect.top) {
    container.scrollTo({ top: Math.max(0, container.scrollTop + (cardRect.top - cRect.top) - 8), behavior: 'auto' })
  } else if (cardRect.bottom > cRect.bottom) {
    container.scrollTo({ top: Math.max(0, container.scrollTop + (cardRect.bottom - cRect.bottom) + 8), behavior: 'auto' })
  }
}

function jumpToPage(pageNum: number) {
  const clamped = Math.min(totalPages.value, Math.max(1, Math.floor(pageNum)))
  if (!clamped || totalPages.value === 0) return
  currentPage.value = clamped
  pageInput.value = String(clamped)
  const slot = pageSlotRefs.get(clamped)
  if (slot && viewerRef.value) {
    isProgrammaticScroll = true
    if (programmaticTimer != null) clearTimeout(programmaticTimer)
    scrollSlotToViewerTop(slot)
    programmaticTimer = window.setTimeout(() => {
      isProgrammaticScroll = false
    }, 250)
  }
  scheduleVisibleMainPages()
  syncActiveThumbIntoView()
}

function submitPageInput() {
  const parsed = Number.parseInt(pageInput.value, 10)
  if (Number.isFinite(parsed)) {
    jumpToPage(parsed)
  } else {
    pageInput.value = String(currentPage.value)
  }
}

function changePage(delta: number) {
  jumpToPage(currentPage.value + delta)
}

function computeFitWidthScale(): number {
  const container = viewerRef.value
  if (!container || basePageWidth.value <= 0) return 1.2
  const available = Math.max(320, container.clientWidth - 48)
  return Math.min(2.5, Math.max(0.5, Number((available / basePageWidth.value).toFixed(2))))
}

async function rerenderAllVisibleForScale() {
  const anchorPage = currentPage.value
  cancelAllMainRenders()
  renderedMainPages.clear()
  await nextTick()
  const slot = pageSlotRefs.get(anchorPage)
  if (slot) {
    isProgrammaticScroll = true
    if (programmaticTimer != null) clearTimeout(programmaticTimer)
    scrollSlotToViewerTop(slot)
    programmaticTimer = window.setTimeout(() => {
      isProgrammaticScroll = false
    }, 200)
  }
  scheduleVisibleMainPages()
}

function changeScale(delta: number) {
  fitWidth.value = false
  scale.value = Math.min(3, Math.max(0.5, Number((scale.value + delta).toFixed(2))))
  void rerenderAllVisibleForScale()
}

function toggleFitWidth() {
  fitWidth.value = !fitWidth.value
  if (fitWidth.value) {
    scale.value = computeFitWidthScale()
    void rerenderAllVisibleForScale()
  }
}

async function resolveDestPageNumber(dest: string | unknown[] | null): Promise<number | null> {
  if (!pdfDoc || !dest) return null
  try {
    let explicitDest: unknown[] | null = null
    if (typeof dest === 'string') {
      explicitDest = (await pdfDoc.getDestination(dest)) as unknown[] | null
    } else if (Array.isArray(dest)) {
      explicitDest = dest
    }
    if (!explicitDest || explicitDest.length === 0) return null
    const refObj = explicitDest[0]
    if (typeof refObj === 'number') {
      return refObj + 1
    }
    if (refObj && typeof refObj === 'object') {
      const idx = await pdfDoc.getPageIndex(refObj as any)
      return idx + 1
    }
  } catch {
    return null
  }
  return null
}

async function loadOutlineAsync(doc: pdfjsLib.PDFDocumentProxy, gen: number) {
  outlineLoading.value = true
  try {
    const rawOutline = await doc.getOutline()
    if (gen !== loadGeneration) return
    if (!rawOutline || rawOutline.length === 0) {
      outlineItems.value = []
      sidebarTab.value = 'thumbs'
      return
    }

    let idSeq = 0
    const flatNodes: PdfOutlineEntry[] = []
    const buildNodes = (items: any[]): PdfOutlineEntry[] =>
      items.map((item) => {
        const entry: PdfOutlineEntry = {
          id: `ol-${++idSeq}`,
          title: (item.title || '未命名章节').trim(),
          dest: item.dest ?? null,
          pageNumber: null,
          children: Array.isArray(item.items) && item.items.length > 0 ? buildNodes(item.items) : [],
        }
        flatNodes.push(entry)
        return entry
      })

    outlineItems.value = buildNodes(rawOutline)
    // Document has bookmarks: show outline tab by default
    sidebarTab.value = 'outline'

    // Progressively resolve page numbers in background without blocking main thread
    for (let i = 0; i < flatNodes.length; i++) {
      if (gen !== loadGeneration || !pdfDoc) return
      const node = flatNodes[i]
      if (node.pageNumber == null && node.dest) {
        node.pageNumber = await resolveDestPageNumber(node.dest)
      }
      if (i % 10 === 9) {
        await yieldToMain()
      }
    }
  } catch (err) {
    console.warn('Failed to load PDF outline:', err)
    outlineItems.value = []
  } finally {
    if (gen === loadGeneration) {
      outlineLoading.value = false
    }
  }
}

async function handleOutlineSelect(node: PdfOutlineEntry) {
  if (node.pageNumber != null) {
    jumpToPage(node.pageNumber)
    return
  }
  if (node.dest) {
    const resolved = await resolveDestPageNumber(node.dest)
    if (resolved != null) {
      node.pageNumber = resolved
      jumpToPage(resolved)
    }
  }
}

function parseTotalLengthFromContentRange(header: string | null): number | undefined {
  if (!header) return undefined
  const m = header.match(/\/(\d+)$/)
  if (!m) return undefined
  const n = Number.parseInt(m[1], 10)
  return Number.isFinite(n) && n > 0 ? n : undefined
}

async function cleanupDocument() {
  indexGeneration++
  if (ocrPollTimer != null) {
    clearTimeout(ocrPollTimer)
    ocrPollTimer = null
  }
  cancelAllMainRenders()
  for (const tl of activeTextLayers.values()) {
    try {
      tl.cancel()
    } catch {}
  }
  activeTextLayers.clear()
  for (const el of pageTextLayerRefs.values()) {
    el.innerHTML = ''
  }
  if (activeThumbRenderTask) {
    try {
      activeThumbRenderTask.cancel()
    } catch {}
    activeThumbRenderTask = null
  }
  teardownObservers()
  renderedMainPages.clear()
  renderedThumbPages.clear()
  pendingThumbQueue = []
  pageTextCache.clear()
  pageTextContentCache.clear()
  renderedHighlightBoxes.value = {}
  allMatches.value = []
  activeMatchIdx.value = -1
  indexingPages.value = false
  indexedPagesCount.value = 0
  isScannedPdf.value = false
  ocrStatus.value = ocrAvailable.value ? 'idle' : 'unavailable'
  ocrCompletedPages.value = 0
  ocrTotalPages.value = 0
  ocrError.value = ''
  ocrLastFetchedPage = 0
  initialQueryJumped = false
  outlineItems.value = []
  outlineFilter.value = ''
  pageSizes.value = {}
  totalPages.value = 0
  currentPage.value = 1
  pageInput.value = '1'
  if (pdfDoc) {
    const old = pdfDoc
    pdfDoc = null
    try {
      await old.destroy()
    } catch {}
  }
}

const CJK_CHAR_RE = /[\p{Script=Han}\p{Script=Hiragana}\p{Script=Katakana}\p{Script=Hangul}]/u
const IMAGE_OPS = new Set<number>([
  (pdfjsLib.OPS as any).paintImageXObject,
  (pdfjsLib.OPS as any).paintInlineImageXObject,
  (pdfjsLib.OPS as any).paintImageXObjectRepeat,
  (pdfjsLib.OPS as any).paintImageMaskXObject,
])

function buildPdfPageTextData(pageNum: number, textContent: any): PdfPageTextData {
  const items: any[] = textContent?.items || []
  let rawText = ''
  const itemSpans: PdfItemSpan[] = []
  let divIdx = 0
  let prevStr = ''
  let prevHasEOL = false
  let prevRight = 0
  let prevFontH = 12

  for (const item of items) {
    if (typeof item?.str !== 'string') continue
    const str: string = item.str
    const tx = Array.isArray(item.transform) ? item.transform : [1, 0, 0, 1, 0, 0]
    const fontH = Math.max(4, Math.hypot(tx[2] || 0, tx[3] || 12))
    const left = Number(tx[4] || 0)
    const width = Number(item.width || 0)

    if (str.length > 0 && rawText.length > 0) {
      const prevEnd = prevStr[prevStr.length - 1] || ''
      const currStart = str[0] || ''
      const bothCJK = CJK_CHAR_RE.test(prevEnd) && CJK_CHAR_RE.test(currStart)
      const hasExplicitSpace = /\s$/.test(prevStr) || /^\s/.test(str)
      const gap = left - prevRight
      if (!hasExplicitSpace && !bothCJK && (prevHasEOL || gap > fontH * 0.22)) {
        rawText += ' '
      }
    }

    const start = rawText.length
    rawText += str
    const end = rawText.length
    itemSpans.push({ divIdx, start, end })

    if (str.length > 0) {
      prevStr = str
      prevRight = left + width
      prevFontH = fontH
    }
    prevHasEOL = Boolean(item.hasEOL)
    divIdx++
  }

  return {
    source: 'native',
    rawText,
    itemSpans,
  }
}

async function ensurePageTextIndexed(pageNum: number, gen: number): Promise<PdfPageTextData | null> {
  const existing = pageTextCache.get(pageNum)
  if (existing) return existing
  if (!pdfDoc || gen !== loadGeneration) return null

  const page = await pdfDoc.getPage(pageNum)
  if (gen !== loadGeneration || !pdfDoc) return null
  const textContent = await page.getTextContent()
  if (gen !== loadGeneration || !pdfDoc) return null

  pageTextContentCache.set(pageNum, textContent)
  const data = buildPdfPageTextData(pageNum, textContent)
  pageTextCache.set(pageNum, data)
  return data
}

async function detectScannedPdfIfNeeded(gen: number) {
  if (!pdfDoc || gen !== loadGeneration || totalPages.value === 0) return
  const sampleCount = Math.min(3, totalPages.value)
  let totalNonWsChars = 0
  let hasImageOp = false

  for (let p = 1; p <= sampleCount; p++) {
    const data = await ensurePageTextIndexed(p, gen)
    if (gen !== loadGeneration || !pdfDoc) return
    if (data && data.rawText.trim().length > 0) {
      totalNonWsChars += data.rawText.trim().length
    }
    if (!hasImageOp && totalNonWsChars === 0) {
      try {
        const page = await pdfDoc.getPage(p)
        const ops = await page.getOperatorList()
        if (ops?.fnArray?.some((fn: number) => IMAGE_OPS.has(fn))) {
          hasImageOp = true
        }
      } catch {}
    }
  }

  if (totalNonWsChars === 0 && hasImageOp && props.meta.mode === 'pdf') {
    isScannedPdf.value = true
    await refreshExistingOcrStatus(gen)
    const hasQuery = Boolean(props.searchOptions?.query?.trim())
    if (hasQuery && ocrAvailable.value && ocrStatus.value === 'idle' && ocrAutoStartedForGen !== gen) {
      ocrAutoStartedForGen = gen
      void triggerBackendOcr()
    }
  } else {
    isScannedPdf.value = false
  }
  emitSearchStatus()
}

async function refreshExistingOcrStatus(gen: number) {
  if (!ocrAvailable.value || props.meta.mode !== 'pdf') return
  try {
    const st = await fetchOcrStatus(props.meta.id, ocrLastFetchedPage)
    if (gen !== loadGeneration) return
    applyOcrResponse(st, gen)
    if (st.status === 'running') {
      scheduleOcrPoll(gen)
    }
  } catch {}
}

function applyOcrResponse(st: Awaited<ReturnType<typeof fetchOcrStatus>>, gen: number) {
  ocrAvailable.value = st.available
  ocrStatus.value = st.status
  ocrCompletedPages.value = st.completedPages || 0
  ocrTotalPages.value = st.totalPages || totalPages.value
  ocrError.value = st.error || ''

  if (st.pages && st.pages.length > 0) {
    for (const p of st.pages) {
      if (p.pageNum > ocrLastFetchedPage) ocrLastFetchedPage = p.pageNum
      pageTextCache.set(p.pageNum, {
        source: 'ocr',
        rawText: p.text || '',
        itemSpans: [],
        ocrPage: p,
      })
      if (renderedMainPages.has(p.pageNum)) {
        void renderOcrTextLayer(p.pageNum, p, gen)
      }
    }
    indexedPagesCount.value = Math.max(indexedPagesCount.value, ocrLastFetchedPage)
    recomputeAllMatches(false)
  }
  emitSearchStatus()
}

function scheduleOcrPoll(gen: number) {
  if (ocrPollTimer != null) clearTimeout(ocrPollTimer)
  ocrPollTimer = window.setTimeout(async () => {
    if (gen !== loadGeneration) return
    try {
      const st = await fetchOcrStatus(props.meta.id, ocrLastFetchedPage)
      if (gen !== loadGeneration) return
      applyOcrResponse(st, gen)
      if (st.status === 'running') {
        scheduleOcrPoll(gen)
      }
    } catch (err: any) {
      if (gen !== loadGeneration) return
      ocrStatus.value = 'error'
      ocrError.value = err?.message || 'OCR 状态轮询失败'
      emitSearchStatus()
    }
  }, 900)
}

async function triggerBackendOcr() {
  const gen = loadGeneration
  if (props.meta.mode !== 'pdf' || !ocrAvailable.value) return
  try {
    const st = await startOcrJob(props.meta.id)
    if (gen !== loadGeneration) return
    applyOcrResponse(st, gen)
    if (st.status === 'running') {
      scheduleOcrPoll(gen)
    }
  } catch (err: any) {
    if (gen !== loadGeneration) return
    ocrStatus.value = 'error'
    ocrError.value = err?.message || '启动 OCR 失败'
    emitSearchStatus()
  }
}

async function renderOcrTextLayer(pageNum: number, ocrPage: OCRPageResult, gen: number) {
  if (gen !== loadGeneration) return
  const container = pageTextLayerRefs.get(pageNum)
  if (!container) return
  container.innerHTML = ''
  const frag = document.createDocumentFragment()
  for (const w of ocrPage.words || []) {
    const span = document.createElement('span')
    span.textContent = w.text
    span.style.position = 'absolute'
    span.style.left = `${(w.x * 100).toFixed(3)}%`
    span.style.top = `${(w.y * 100).toFixed(3)}%`
    span.style.width = `${(w.w * 100).toFixed(3)}%`
    span.style.height = `${(w.h * 100).toFixed(3)}%`
    span.style.fontSize = `${Math.max(8, Math.round(w.h * getPageDisplaySize(pageNum).height * 0.85))}px`
    span.style.lineHeight = '1'
    span.style.color = 'transparent'
    span.style.whiteSpace = 'pre'
    span.style.userSelect = 'text'
    frag.appendChild(span)
  }
  container.appendChild(frag)
}

async function renderPageTextLayer(pageNum: number, page: pdfjsLib.PDFPageProxy, viewport: pdfjsLib.PageViewport, gen: number) {
  if (gen !== loadGeneration || !pdfDoc) return
  const container = pageTextLayerRefs.get(pageNum)
  if (!container) return

  const cached = pageTextCache.get(pageNum)
  if (cached?.source === 'ocr' && cached.ocrPage) {
    await renderOcrTextLayer(pageNum, cached.ocrPage, gen)
    updateHighlightsForPage(pageNum)
    return
  }

  try {
    let textContent = pageTextContentCache.get(pageNum)
    if (!textContent) {
      textContent = await page.getTextContent()
      if (gen !== loadGeneration || !pdfDoc) return
      pageTextContentCache.set(pageNum, textContent)
      if (!pageTextCache.has(pageNum)) {
        pageTextCache.set(pageNum, buildPdfPageTextData(pageNum, textContent))
      }
    }

    const prevTl = activeTextLayers.get(pageNum)
    if (prevTl) {
      try { prevTl.cancel() } catch {}
    }
    container.innerHTML = ''
    container.style.setProperty('--total-scale-factor', String(viewport.scale))

    const tl = new pdfjsLib.TextLayer({
      textContentSource: textContent,
      container,
      viewport,
    })
    activeTextLayers.set(pageNum, tl)
    await tl.render()
    if (gen !== loadGeneration) return
    updateHighlightsForPage(pageNum)
  } catch (err: any) {
    if (err?.name !== 'AbortException') {
      console.warn(`PDF page ${pageNum} text layer error:`, err)
    }
  }
}

async function ensureAllPagesIndexedForSearch() {
  if (!pdfDoc || totalPages.value === 0) return
  const gen = loadGeneration
  const sGen = ++indexGeneration

  if (isScannedPdf.value) {
    if (ocrAvailable.value && ocrStatus.value === 'idle' && ocrAutoStartedForGen !== gen) {
      ocrAutoStartedForGen = gen
      void triggerBackendOcr()
    }
    return
  }

  if (indexedPagesCount.value >= totalPages.value) return

  indexingPages.value = true
  emitSearchStatus()

  try {
    // Prioritize current page and visible pages first for fast immediate hit
    const order: number[] = []
    const seen = new Set<number>()
    const push = (p: number) => {
      if (p >= 1 && p <= totalPages.value && !seen.has(p)) {
        seen.add(p)
        order.push(p)
      }
    }
    push(currentPage.value)
    for (const p of visibleMainPages) push(p)
    for (let p = 1; p <= totalPages.value; p++) push(p)

    let newlyIndexed = 0
    for (const p of order) {
      if (gen !== loadGeneration || sGen !== indexGeneration || !pdfDoc) return
      if (activeMainRenderTasks.size > 0) {
        await new Promise((r) => setTimeout(r, 40))
      }
      if (!pageTextCache.has(p)) {
        await ensurePageTextIndexed(p, gen)
        if (gen !== loadGeneration || sGen !== indexGeneration) return
        newlyIndexed++
      }
      indexedPagesCount.value = pageTextCache.size
      if (newlyIndexed > 0 && (newlyIndexed % 5 === 0 || pageTextCache.size === totalPages.value)) {
        recomputeAllMatches(false)
        emitSearchStatus()
        await yieldToMain()
      }
    }
  } finally {
    if (sGen === indexGeneration && gen === loadGeneration) {
      indexingPages.value = false
      indexedPagesCount.value = pageTextCache.size
      recomputeAllMatches(false)
      emitSearchStatus()
    }
  }
}

function recomputeAllMatches(resetActive: boolean) {
  const opts = props.searchOptions
  if (!opts || !opts.query) {
    allMatches.value = []
    activeMatchIdx.value = -1
    renderedHighlightBoxes.value = {}
    emitSearchStatus()
    return
  }

  const prevActive = activeMatchIdx.value >= 0 ? allMatches.value[activeMatchIdx.value] : null
  const collected: PdfMatchItem[] = []
  for (let p = 1; p <= totalPages.value; p++) {
    const data = pageTextCache.get(p)
    if (!data || !data.rawText) continue
    const pageMatches = findTextMatches(data.rawText, opts)
    pageMatches.forEach((m, idx) => {
      collected.push({
        pageNum: p,
        start: m.start,
        end: m.end,
        matchIdxOnPage: idx,
      })
    })
  }

  allMatches.value = collected
  if (collected.length === 0) {
    activeMatchIdx.value = -1
  } else if (resetActive || !prevActive) {
    activeMatchIdx.value = 0
    if (!initialQueryJumped) {
      initialQueryJumped = true
      void navigateToMatch(0)
    }
  } else {
    const preserved = collected.findIndex(
      (m) => m.pageNum === prevActive.pageNum && m.start === prevActive.start
    )
    activeMatchIdx.value = preserved >= 0 ? preserved : Math.min(activeMatchIdx.value, collected.length - 1)
  }

  updateAllRenderedHighlights()
  emitSearchStatus()
}

function updateAllRenderedHighlights() {
  for (const p of renderedMainPages) {
    updateHighlightsForPage(p)
  }
}

function updateHighlightsForPage(pageNum: number) {
  const opts = props.searchOptions
  if (!opts || !opts.query || allMatches.value.length === 0) {
    if (renderedHighlightBoxes.value[pageNum]?.length) {
      const copy = { ...renderedHighlightBoxes.value }
      delete copy[pageNum]
      renderedHighlightBoxes.value = copy
    }
    return
  }

  const pageMatches: Array<{ match: PdfMatchItem; globalIdx: number }> = []
  allMatches.value.forEach((m, idx) => {
    if (m.pageNum === pageNum) pageMatches.push({ match: m, globalIdx: idx })
  })
  if (pageMatches.length === 0) {
    if (renderedHighlightBoxes.value[pageNum]?.length) {
      const copy = { ...renderedHighlightBoxes.value }
      delete copy[pageNum]
      renderedHighlightBoxes.value = copy
    }
    return
  }

  const data = pageTextCache.get(pageNum)
  if (!data) return

  const boxes: PdfHighlightBox[] = []
  const showAll = opts.highlightAll

  if (data.source === 'ocr' && data.ocrPage) {
    const words = data.ocrPage.words || []
    for (const { match, globalIdx } of pageMatches) {
      const isActive = globalIdx === activeMatchIdx.value
      if (!showAll && !isActive) continue
      for (const w of words) {
        if (w.end <= match.start || w.start >= match.end) continue
        const wordLen = Math.max(1, w.end - w.start)
        const subStart = Math.max(match.start, w.start) - w.start
        const subEnd = Math.min(match.end, w.end) - w.start
        const ratioStart = subStart / wordLen
        const ratioWidth = (subEnd - subStart) / wordLen
        boxes.push({
          key: `ocr-${pageNum}-${globalIdx}-${w.start}`,
          leftPct: (w.x + w.w * ratioStart) * 100,
          topPct: w.y * 100,
          widthPct: Math.max(0.4, w.w * ratioWidth * 100),
          heightPct: Math.max(0.8, w.h * 100),
          active: isActive,
        })
      }
    }
    renderedHighlightBoxes.value = { ...renderedHighlightBoxes.value, [pageNum]: boxes }
    return
  }

  const tl = activeTextLayers.get(pageNum)
  const slot = pageSlotRefs.get(pageNum)
  if (!tl || !slot) return
  const slotRect = slot.getBoundingClientRect()
  if (slotRect.width <= 0 || slotRect.height <= 0) return

  const textDivs = tl.textDivs
  const spans = data.itemSpans

  for (const { match, globalIdx } of pageMatches) {
    const isActive = globalIdx === activeMatchIdx.value
    if (!showAll && !isActive) continue

    for (const sp of spans) {
      if (sp.end <= match.start || sp.start >= match.end) continue
      const div = textDivs[sp.divIdx]
      const txtNode = div?.firstChild
      if (!txtNode || txtNode.nodeType !== Node.TEXT_NODE) continue

      const localStart = Math.max(0, match.start - sp.start)
      const localEnd = Math.min((txtNode as Text).length, match.end - sp.start)
      if (localEnd <= localStart) continue

      const range = document.createRange()
      range.setStart(txtNode, localStart)
      range.setEnd(txtNode, localEnd)
      const rects = range.getClientRects()
      for (let rIdx = 0; rIdx < rects.length; rIdx++) {
        const r = rects[rIdx]
        if (r.width <= 0 || r.height <= 0) continue
        boxes.push({
          key: `pdf-${pageNum}-${globalIdx}-${sp.divIdx}-${rIdx}`,
          leftPct: ((r.left - slotRect.left) / slotRect.width) * 100,
          topPct: ((r.top - slotRect.top) / slotRect.height) * 100,
          widthPct: (r.width / slotRect.width) * 100,
          heightPct: (r.height / slotRect.height) * 100,
          active: isActive,
        })
      }
    }
  }

  renderedHighlightBoxes.value = { ...renderedHighlightBoxes.value, [pageNum]: boxes }
}

async function navigateToMatch(index: number) {
  const total = allMatches.value.length
  if (total === 0) return
  const normalized = ((index % total) + total) % total
  activeMatchIdx.value = normalized
  const target = allMatches.value[normalized]
  emitSearchStatus()

  if (target.pageNum !== currentPage.value || !renderedMainPages.has(target.pageNum)) {
    jumpToPage(target.pageNum)
    await nextTick()
  }

  // Wait briefly if canvas/TextLayer for target page is still rendering
  const deadline = Date.now() + 1200
  while (!renderedHighlightBoxes.value[target.pageNum]?.some((b) => b.active) && Date.now() < deadline) {
    updateHighlightsForPage(target.pageNum)
    if (renderedHighlightBoxes.value[target.pageNum]?.some((b) => b.active)) break
    await new Promise((r) => setTimeout(r, 40))
  }

  updateAllRenderedHighlights()
  await nextTick()
  const slot = pageSlotRefs.get(target.pageNum)
  const activeEl = slot?.querySelector<HTMLElement>('.pdf-hl-rect-active')
  if (activeEl && viewerRef.value) {
    const container = viewerRef.value
    const rect = activeEl.getBoundingClientRect()
    const cRect = container.getBoundingClientRect()
    const top = container.scrollTop + (rect.top - cRect.top) - cRect.height * 0.38
    container.scrollTo({ top: Math.max(0, top), behavior: 'smooth' })
  }
}

function searchNext() {
  if (allMatches.value.length === 0) return
  void navigateToMatch(activeMatchIdx.value + 1)
}

function searchPrev() {
  if (allMatches.value.length === 0) return
  void navigateToMatch(activeMatchIdx.value - 1)
}

function emitSearchStatus() {
  emit('search-status', {
    supported: true,
    total: allMatches.value.length,
    currentIndex: allMatches.value.length > 0 && activeMatchIdx.value >= 0 ? activeMatchIdx.value + 1 : 0,
    indexing: indexingPages.value,
    indexedPages: indexedPagesCount.value,
    totalPages: totalPages.value,
    isScannedPdf: isScannedPdf.value,
    ocrAvailable: ocrAvailable.value,
    ocrStatus: ocrStatus.value,
    ocrCompletedPages: ocrCompletedPages.value,
    ocrTotalPages: ocrTotalPages.value || totalPages.value,
    ocrError: ocrError.value,
  })
}

defineExpose({
  searchNext,
  searchPrev,
  triggerOcr: () => void triggerBackendOcr(),
})

async function loadPdf() {
  const gen = ++loadGeneration
  loading.value = true
  errorMsg.value = ''
  needPassword.value = false
  loadingHint.value =
    props.usePdfEndpoint || props.meta.mode === 'office_pdf'
      ? '正在转换并分片加载 PDF...'
      : '正在按需分片加载首页...'

  await cleanupDocument()
  if (gen !== loadGeneration) return

  try {
    let knownLength: number | undefined =
      !props.usePdfEndpoint && props.meta.mode === 'pdf' && props.meta.size > 0
        ? props.meta.size
        : undefined

    // Pre-flight check for Office conversion errors (423 PASSWORD_REQUIRED, 422 MEMORY_LIMIT_EXCEEDED)
    // and grab exact Content-Range total length so PDF.js skips a full-file GET request.
    if (props.usePdfEndpoint || props.meta.mode === 'office_pdf') {
      const probe = await fetch(targetUrl.value, { headers: { Range: 'bytes=0-0' } })
      if (gen !== loadGeneration) return
      if (!probe.ok && probe.status !== 206) {
        const body = await probe.json().catch(() => ({}))
        if (probe.status === 423 || body.code === 'PASSWORD_REQUIRED') {
          needPassword.value = true
          loading.value = false
          return
        }
        throw new Error(body.error || `PDF 转换失败 (HTTP ${probe.status})`)
      }
      knownLength =
        parseTotalLengthFromContentRange(probe.headers.get('Content-Range')) ??
        (Number(probe.headers.get('Content-Length')) || undefined)
    }

    // Strict on-demand Range loading: disableStream=true + disableAutoFetch=true + known length
    // ensures Linearized/large PDFs only fetch ~256KB chunks needed for page 1 instead of all 13MB+.
    const loadingTask = pdfjsLib.getDocument({
      url: targetUrl.value,
      length: knownLength,
      rangeChunkSize: RANGE_CHUNK_SIZE,
      disableRange: false,
      disableStream: true,
      disableAutoFetch: true,
      cMapUrl: resolvePdfAssetUrl('pdfjs/cmaps/'),
      cMapPacked: true,
      standardFontDataUrl: resolvePdfAssetUrl('pdfjs/standard_fonts/'),
      wasmUrl: resolvePdfAssetUrl('pdfjs/wasm/'),
      iccUrl: resolvePdfAssetUrl('pdfjs/iccs/'),
      password: passwordInput.value || undefined,
    })

    const doc = await loadingTask.promise
    if (gen !== loadGeneration) {
      await doc.destroy()
      return
    }
    pdfDoc = doc
    totalPages.value = doc.numPages
    currentPage.value = 1
    pageInput.value = '1'

    // Read page 1 dimensions immediately to establish accurate placeholder heights (zero CLS)
    const firstPage = await doc.getPage(1)
    if (gen !== loadGeneration) return
    const firstVp = firstPage.getViewport({ scale: 1 })
    basePageWidth.value = firstVp.width
    basePageHeight.value = firstVp.height
    pageSizes.value = { 1: { width: firstVp.width, height: firstVp.height } }

    loading.value = false
    await nextTick()

    // Pick a comfortable default scale if document is very wide (e.g. landscape PPT)
    if (viewerRef.value) {
      const avail = viewerRef.value.clientWidth - 48
      if (avail > 320 && firstVp.width * scale.value > avail) {
        scale.value = Math.min(1.5, Math.max(0.6, Number((avail / firstVp.width).toFixed(2))))
      }
    }

    setupObservers()
    // Render page 1 immediately for fastest Time-to-First-Page
    await renderMainPage(1, gen)
    scheduleVisibleMainPages()

    // Detect scanned PDFs and start background text indexing if search is active
    void detectScannedPdfIfNeeded(gen).then(() => {
      if (gen !== loadGeneration) return
      if (props.searchActive || props.searchOptions?.query) {
        void ensureAllPagesIndexedForSearch()
      }
    })

    // Load PDF outline/bookmarks asynchronously after page 1 is already painted
    void loadOutlineAsync(doc, gen)
  } catch (err: any) {
    if (gen !== loadGeneration) return
    if (err?.name === 'PasswordException') {
      needPassword.value = true
      loading.value = false
      return
    }
    errorMsg.value = err?.message || 'PDF 加载失败'
    loading.value = false
  }
}

function handleKeydown(e: KeyboardEvent) {
  const tag = (e.target as HTMLElement | null)?.tagName
  if (tag === 'INPUT' || tag === 'TEXTAREA') return
  if (e.key === 'ArrowLeft' || e.key === 'PageUp') {
    e.preventDefault()
    changePage(-1)
  } else if (e.key === 'ArrowRight' || e.key === 'PageDown') {
    e.preventDefault()
    changePage(1)
  }
}

watch(sidebarTab, async (tab) => {
  if (tab === 'thumbs') {
    await nextTick()
    setupObservers()
    syncActiveThumbIntoView()
  }
})

watch(sidebarOpen, async (open) => {
  if (open) {
    await nextTick()
    setupObservers()
    if (sidebarTab.value === 'thumbs') syncActiveThumbIntoView()
  }
  if (fitWidth.value) {
    await nextTick()
    scale.value = computeFitWidthScale()
    void rerenderAllVisibleForScale()
  }
})

onMounted(() => {
  void fetchPublicConfig().then((cfg) => {
    ocrAvailable.value = Boolean(cfg.ocrAvailable)
    if (!ocrAvailable.value) ocrStatus.value = 'unavailable'
    emitSearchStatus()
  })
  void loadPdf()
  window.addEventListener('keydown', handleKeydown)
  if (typeof ResizeObserver !== 'undefined') {
    resizeObserver = new ResizeObserver(() => {
      if (fitWidth.value && pdfDoc) {
        const nextScale = computeFitWidthScale()
        if (Math.abs(nextScale - scale.value) > 0.03) {
          scale.value = nextScale
          void rerenderAllVisibleForScale()
        }
      }
    })
  }
})

watch(viewerRef, (el, prev) => {
  if (prev) resizeObserver?.unobserve(prev)
  if (el) resizeObserver?.observe(el)
})

watch(() => [props.meta.id, props.singlePage, props.usePdfEndpoint], () => {
  void loadPdf()
})

watch(
  () => [
    props.searchOptions?.query,
    props.searchOptions?.caseSensitive,
    props.searchOptions?.matchDiacritics,
    props.searchOptions?.wholeWord,
    props.searchOptions?.highlightAll,
    props.searchActive,
  ],
  (
    [q, cs, md, ww, ha, active],
    [prevQ, prevCs, prevMd, prevWw]
  ) => {
    const queryChanged = q !== prevQ || cs !== prevCs || md !== prevMd || ww !== prevWw
    if (queryChanged) {
      initialQueryJumped = false
    }
    if ((active || q) && pdfDoc) {
      void ensureAllPagesIndexedForSearch()
    }
    if (queryChanged) {
      recomputeAllMatches(true)
    } else if (ha !== undefined) {
      updateAllRenderedHighlights()
    }
  }
)

onBeforeUnmount(async () => {
  loadGeneration++
  indexGeneration++
  window.removeEventListener('keydown', handleKeydown)
  if (scrollEndFallbackTimer != null) clearTimeout(scrollEndFallbackTimer)
  if (programmaticTimer != null) clearTimeout(programmaticTimer)
  if (ocrPollTimer != null) clearTimeout(ocrPollTimer)
  resizeObserver?.disconnect()
  await cleanupDocument()
})
</script>

<template>
  <div class="h-full flex-1 flex flex-col min-h-0 overflow-clip">
    <!-- Secondary PDF Toolbar -->
    <div class="h-11 shrink-0 bg-white border-b border-slate-200 px-3 flex items-center justify-between gap-2 text-xs z-10">
      <div class="flex items-center gap-1.5">
        <button
          type="button"
          class="inline-flex items-center gap-1.5 px-2 py-1.5 rounded-md transition-colors cursor-pointer"
          :class="sidebarOpen ? 'bg-slate-900 text-white' : 'text-slate-600 hover:bg-slate-100'"
          :aria-expanded="sidebarOpen"
          title="切换左侧目录/缩略图"
          @click="sidebarOpen = !sidebarOpen"
        >
          <PanelLeft class="w-4 h-4" />
          <span class="hidden sm:inline">{{ hasOutline ? '目录' : '缩略图' }}</span>
        </button>

        <div class="h-4 w-px bg-slate-200 mx-1" />

        <button
          type="button"
          class="p-1.5 rounded hover:bg-slate-100 disabled:opacity-40 cursor-pointer"
          :disabled="currentPage <= 1"
          aria-label="上一页"
          @click="changePage(-1)"
        >
          <ChevronLeft class="w-4 h-4" />
        </button>

        <form class="flex items-center gap-1" @submit.prevent="submitPageInput">
          <input
            v-model="pageInput"
            type="text"
            inputmode="numeric"
            aria-label="当前页码"
            class="w-11 text-center rounded border border-slate-200 py-0.5 text-xs font-medium text-slate-800 focus:border-slate-900 focus:outline-none tabular-nums"
            @blur="submitPageInput"
          />
          <span class="text-slate-400 tabular-nums">/ {{ totalPages || '-' }}</span>
        </form>

        <button
          type="button"
          class="p-1.5 rounded hover:bg-slate-100 disabled:opacity-40 cursor-pointer"
          :disabled="currentPage >= totalPages"
          aria-label="下一页"
          @click="changePage(1)"
        >
          <ChevronRight class="w-4 h-4" />
        </button>
      </div>

      <div class="flex items-center gap-1.5">
        <button
          type="button"
          class="inline-flex items-center gap-1 px-2 py-1 rounded transition-colors cursor-pointer"
          :class="fitWidth ? 'bg-slate-900 text-white' : 'text-slate-600 hover:bg-slate-100'"
          title="适应宽度"
          @click="toggleFitWidth"
        >
          <Maximize2 class="w-3.5 h-3.5" />
          <span class="hidden sm:inline">适宽</span>
        </button>

        <button type="button" class="p-1.5 rounded hover:bg-slate-100 cursor-pointer" aria-label="缩小" @click="changeScale(-0.2)">
          <ZoomOut class="w-4 h-4" />
        </button>
        <span class="w-11 text-center font-medium text-slate-700 tabular-nums">{{ Math.round(scale * 100) }}%</span>
        <button type="button" class="p-1.5 rounded hover:bg-slate-100 cursor-pointer" aria-label="放大" @click="changeScale(0.2)">
          <ZoomIn class="w-4 h-4" />
        </button>
      </div>
    </div>

    <!-- Main Body: Collapsible Sidebar + Virtualized PDF Canvas Scroll Area -->
    <div class="flex-1 min-h-0 flex overflow-clip">
      <!-- Left Sidebar: Outline + Thumbnails (kkFileView-style) -->
      <aside
        v-if="sidebarOpen && !loading && !errorMsg && !needPassword"
        class="w-64 shrink-0 bg-white border-r border-slate-200 flex flex-col min-h-0"
        aria-label="文档导航侧边栏"
      >
        <div class="shrink-0 p-2 border-b border-slate-100 flex items-center gap-1 bg-slate-50/70">
          <button
            type="button"
            class="flex-1 inline-flex items-center justify-center gap-1.5 py-1.5 px-2 rounded-md text-xs font-medium transition-colors cursor-pointer"
            :class="sidebarTab === 'outline' ? 'bg-white text-slate-900 shadow-xs border border-slate-200' : 'text-slate-500 hover:text-slate-800'"
            @click="sidebarTab = 'outline'"
          >
            <ListTree class="w-3.5 h-3.5" />
            <span>目录</span>
          </button>
          <button
            type="button"
            class="flex-1 inline-flex items-center justify-center gap-1.5 py-1.5 px-2 rounded-md text-xs font-medium transition-colors cursor-pointer"
            :class="sidebarTab === 'thumbs' ? 'bg-white text-slate-900 shadow-xs border border-slate-200' : 'text-slate-500 hover:text-slate-800'"
            @click="sidebarTab = 'thumbs'"
          >
            <LayoutGrid class="w-3.5 h-3.5" />
            <span>缩略图</span>
          </button>
        </div>

        <!-- Tab 1: Outline / Bookmarks -->
        <div v-if="sidebarTab === 'outline'" class="flex-1 min-h-0 flex flex-col">
          <div v-if="outlineItems.length > 8" class="p-2 border-b border-slate-100">
            <div class="relative">
              <Search class="w-3.5 h-3.5 text-slate-400 absolute left-2.5 top-1/2 -translate-y-1/2 pointer-events-none" />
              <input
                v-model="outlineFilter"
                type="search"
                placeholder="筛选章节..."
                class="w-full pl-8 pr-2.5 py-1 text-xs rounded-md border border-slate-200 focus:border-slate-900 focus:outline-none"
              />
            </div>
          </div>

          <div class="flex-1 overflow-y-auto p-2 space-y-0.5">
            <div v-if="outlineLoading" class="py-8 text-center text-xs text-slate-400">
              正在读取章节目录...
            </div>
            <div v-else-if="!hasOutline" class="py-10 px-4 text-center space-y-2">
              <p class="text-xs text-slate-500">该 PDF 未嵌入书签目录</p>
              <button
                type="button"
                class="inline-flex items-center gap-1 rounded-md bg-slate-100 px-2.5 py-1 text-xs font-medium text-slate-700 hover:bg-slate-200 cursor-pointer"
                @click="sidebarTab = 'thumbs'"
              >
                <LayoutGrid class="w-3.5 h-3.5" />
                <span>切换到页面缩略图</span>
              </button>
            </div>
            <div v-else-if="filteredOutline.length === 0" class="py-8 text-center text-xs text-slate-400">
              无匹配章节
            </div>
            <template v-else>
              <PdfOutlineNode
                v-for="item in filteredOutline"
                :key="item.id"
                :node="item"
                :active-page="currentPage"
                @select="handleOutlineSelect"
              />
            </template>
          </div>
        </div>

        <!-- Tab 2: Lazy-rendered Page Thumbnails -->
        <div
          v-else
          ref="thumbsScrollRef"
          class="flex-1 overflow-y-auto p-3 space-y-3 bg-slate-50/50"
        >
          <button
            v-for="p in pageNumbers"
            :key="p"
            :ref="(el) => setThumbCardRef(p, el)"
            :data-thumb-page="p"
            type="button"
            class="pdf-thumb-card w-full flex flex-col items-center gap-1.5 p-2 rounded-lg transition-all cursor-pointer"
            :class="
              p === currentPage
                ? 'bg-slate-900/5 ring-2 ring-slate-900'
                : 'hover:bg-slate-200/60'
            "
            :aria-current="p === currentPage ? 'page' : undefined"
            @click="jumpToPage(p)"
          >
            <div
              class="bg-white shadow-xs rounded-xs overflow-hidden border border-slate-200 flex items-center justify-center"
              :style="{
                width: `${getThumbDisplaySize(p).width}px`,
                height: `${getThumbDisplaySize(p).height}px`,
              }"
            >
              <canvas
                :ref="(el) => setThumbCanvasRef(p, el)"
                class="block w-full h-full"
              />
            </div>
            <span
              class="text-[11px] tabular-nums"
              :class="p === currentPage ? 'font-semibold text-slate-900' : 'text-slate-500'"
            >
              第 {{ p }} 页
            </span>
          </button>
        </div>
      </aside>

      <!-- Main PDF Scroll Viewport -->
      <div
        ref="viewerRef"
        class="flex-1 min-w-0 overflow-auto bg-slate-100 p-4 sm:p-6"
        @scroll.passive="handleViewerScroll"
        @scrollend="handleViewerScrollEnd"
      >
        <div v-if="needPassword" class="mx-auto mt-16 w-full max-w-sm rounded-xl bg-white border border-slate-200 p-6 shadow-sm text-center">
          <Lock class="w-8 h-8 mx-auto text-slate-500 mb-3" />
          <h2 class="text-sm font-semibold text-slate-900">此文档受密码保护</h2>
          <p class="mt-1 text-xs text-slate-500">请输入文档打开密码后继续预览</p>
          <form class="mt-4 flex gap-2" @submit.prevent="loadPdf">
            <input
              v-model="passwordInput"
              type="password"
              placeholder="输入密码"
              class="flex-1 rounded-lg border border-slate-200 px-3 py-1.5 text-sm focus:border-slate-900 focus:outline-none"
            />
            <button type="submit" class="rounded-lg bg-slate-900 px-3 py-1.5 text-xs font-medium text-white cursor-pointer">
              解锁
            </button>
          </form>
        </div>

        <div v-else-if="loading" class="mt-24 flex flex-col items-center justify-center gap-2 text-sm text-slate-500">
          <div class="w-6 h-6 rounded-full border-2 border-slate-300 border-t-slate-800 animate-spin" />
          <span>{{ loadingHint }}</span>
        </div>

        <div v-else-if="errorMsg" class="mx-auto mt-20 max-w-md rounded-xl bg-red-50 border border-red-200 p-4 text-xs text-red-700">
          {{ errorMsg }}
        </div>

        <div v-else class="flex flex-col items-center gap-4">
          <div
            v-for="p in pageNumbers"
            :key="p"
            :ref="(el) => setPageSlotRef(p, el)"
            :data-page="p"
            class="pdf-page-slot relative bg-white shadow-md rounded-xs overflow-hidden flex items-center justify-center shrink-0"
            :style="{
              width: `${getPageDisplaySize(p).width}px`,
              height: `${getPageDisplaySize(p).height}px`,
              '--total-scale-factor': String(scale),
            }"
          >
            <canvas
              :ref="(el) => setPageCanvasRef(p, el)"
              class="block"
            />
            <div class="pdf-highlight-layer pointer-events-none absolute inset-0 z-[1]" aria-hidden="true">
              <div
                v-for="box in renderedHighlightBoxes[p]"
                :key="box.key"
                class="pdf-hl-rect absolute rounded-[2px]"
                :class="box.active ? 'pdf-hl-rect-active' : ''"
                :style="{
                  left: `${box.leftPct}%`,
                  top: `${box.topPct}%`,
                  width: `${box.widthPct}%`,
                  height: `${box.heightPct}%`,
                }"
              />
            </div>
            <div
              :ref="(el) => setPageTextLayerRef(p, el)"
              class="pdf-text-layer textLayer z-[2]"
            />
          </div>
        </div>
      </div>
    </div>
  </div>
</template>

<style scoped>
.pdf-page-slot {
  content-visibility: auto;
  contain-intrinsic-size: auto 714px auto 1010px;
}

.pdf-thumb-card {
  content-visibility: auto;
  contain-intrinsic-size: auto 164px auto 235px;
}

@supports not (content-visibility: auto) {
  .pdf-page-slot,
  .pdf-thumb-card {
    contain: layout style paint;
  }
}

.pdf-hl-rect {
  background-color: rgba(250, 204, 21, 0.44);
}

.pdf-hl-rect-active {
  background-color: rgba(234, 88, 12, 0.56);
  outline: 1.5px solid rgba(194, 65, 12, 0.9);
}

.pdf-text-layer {
  position: absolute;
  inset: 0;
  overflow: clip;
  line-height: 1;
  transform-origin: 0 0;
  user-select: text;
  --min-font-size: 1;
  --text-scale-factor: calc(var(--total-scale-factor, 1) * var(--min-font-size));
  --min-font-size-inv: calc(1 / var(--min-font-size));
}

.pdf-text-layer :deep(span),
.pdf-text-layer :deep(br) {
  color: transparent;
  position: absolute;
  white-space: pre;
  cursor: text;
  transform-origin: 0% 0%;
}

.pdf-text-layer :deep(> :not(.markedContent)),
.pdf-text-layer :deep(.markedContent span:not(.markedContent)) {
  --font-height: 0;
  font-size: calc(var(--text-scale-factor) * var(--font-height));
  --scale-x: 1;
  --rotate: 0deg;
  transform: rotate(var(--rotate)) scaleX(var(--scale-x)) scale(var(--min-font-size-inv));
}

.pdf-text-layer :deep(.markedContent) {
  display: contents;
}

.pdf-text-layer :deep(::selection) {
  background: rgba(59, 130, 246, 0.28);
}
</style>
