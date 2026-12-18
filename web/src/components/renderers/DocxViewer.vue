<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { renderAsync } from 'docx-preview'
import {
  PanelLeft,
  ListTree,
  FileText,
  ZoomIn,
  ZoomOut,
  RotateCcw,
  Search,
  ChevronLeft,
  ChevronRight,
} from 'lucide-vue-next'
import { getRawFileUrl, type FileMeta } from '@/api/client'
import { useDomSearch } from '@/composables/useDomSearch'
import type { SearchOptions, SearchStatus } from '@/types/search'

interface DocxHeadingItem {
  id: string
  title: string
  level: number
  indent: number
  pageNum: number
  el: HTMLElement
}

interface DocxPageItem {
  pageNum: number
  snippet: string
  el: HTMLElement
}

const props = defineProps<{
  meta: FileMeta
  searchOptions?: SearchOptions
  searchActive?: boolean
}>()

const emit = defineEmits<{
  (e: 'fallback-pdf'): void
  (e: 'search-status', status: SearchStatus): void
}>()

const loading = ref(true)
const loadingHint = ref('正在下载文档...')
const errorMsg = ref('')

const sidebarOpen = ref(typeof window !== 'undefined' ? window.innerWidth >= 900 : true)
const sidebarTab = ref<'outline' | 'pages'>('outline')
const outlineFilter = ref('')

const headings = ref<DocxHeadingItem[]>([])
const pages = ref<DocxPageItem[]>([])
const activeHeadingId = ref('')
const currentPage = ref(1)
const scale = ref(1)

const viewerRef = ref<HTMLElement | null>(null)
const styleHostRef = ref<HTMLElement | null>(null)
const contentHostRef = ref<HTMLElement | null>(null)

let loadGeneration = 0
let scrollEndFallbackTimer: number | null = null
let isProgrammaticScroll = false
let programmaticTimer: number | null = null
let createdBlobUrls: string[] = []

const contentReady = computed(() => !loading.value && !errorMsg.value)
const { runSearch, clearSearch, searchNext, searchPrev } = useDomSearch({
  containerRef: contentHostRef,
  scrollHostRef: viewerRef,
  ready: contentReady,
  getSearchOptions: () => props.searchOptions,
  emitStatus: (st) => emit('search-status', st),
})

defineExpose({
  searchNext,
  searchPrev,
})
const totalPages = computed(() => pages.value.length)
const hasHeadings = computed(() => headings.value.length > 0)

const filteredHeadings = computed(() => {
  const q = outlineFilter.value.trim().toLowerCase()
  if (!q) return headings.value
  return headings.value.filter((h) => h.title.toLowerCase().includes(q))
})

function revokeCreatedBlobs() {
  for (const url of createdBlobUrls) {
    try {
      URL.revokeObjectURL(url)
    } catch {}
  }
  createdBlobUrls = []
}

function collectBlobUrls(root: HTMLElement) {
  const imgs = root.querySelectorAll('img[src^="blob:"]')
  imgs.forEach((img) => {
    const src = img.getAttribute('src')
    if (src) createdBlobUrls.push(src)
  })
}

async function fetchArrayBufferWithProgress(url: string, gen: number): Promise<ArrayBuffer> {
  const res = await fetch(url)
  if (!res.ok) {
    throw new Error(`加载 DOCX 失败 (HTTP ${res.status})`)
  }
  const contentLength = Number(res.headers.get('Content-Length') || props.meta.size || 0)
  if (!res.body || !contentLength) {
    return res.arrayBuffer()
  }

  const reader = res.body.getReader()
  const chunks: Uint8Array[] = []
  let received = 0
  while (true) {
    const { done, value } = await reader.read()
    if (gen !== loadGeneration) {
      await reader.cancel().catch(() => {})
      throw new Error('aborted')
    }
    if (done) break
    if (value) {
      chunks.push(value)
      received += value.byteLength
      const pct = Math.min(99, Math.round((received / contentLength) * 100))
      loadingHint.value = `正在下载文档 (${pct}%)...`
    }
  }

  const merged = new Uint8Array(received)
  let offset = 0
  for (const chunk of chunks) {
    merged.set(chunk, offset)
    offset += chunk.byteLength
  }
  return merged.buffer
}

function extractOutlineAndPages(wordDoc: any, root: HTMLElement) {
  // 1. Build CSS class -> outline level map from parsed Word stylesPart
  const classToLevel = new Map<string, number>()
  const styles: any[] = wordDoc?.stylesPart?.styles || []
  for (const st of styles) {
    const cssName: string | undefined = st?.cssName
    if (!cssName) continue
    const ol = st?.paragraphProps?.outlineLevel
    if (typeof ol === 'number' && ol >= 0 && ol <= 8) {
      classToLevel.set(cssName, ol + 1)
      continue
    }
    const nameStr = String(st?.name || '')
    const m = nameStr.match(/^(?:heading|标题)\s*(\d+)$/i)
    if (m) {
      classToLevel.set(cssName, Number(m[1]))
    }
  }

  // 2. Collect rendered page sections and optimize off-screen images + containment
  const sectionEls = Array.from(root.querySelectorAll<HTMLElement>('section.docx'))
  const sectionIndexMap = new Map<HTMLElement, number>()
  const pageList: DocxPageItem[] = []

  sectionEls.forEach((sec, idx) => {
    const pageNum = idx + 1
    sectionIndexMap.set(sec, pageNum)

    // Apply content-visibility containment on pages below the fold
    if (idx > 0) {
      sec.classList.add('docx-deferred-section')
    }

    // Optimize embedded images (lazy decode off-screen images; prioritize page 1)
    const imgs = sec.querySelectorAll<HTMLImageElement>('img')
    imgs.forEach((img) => {
      img.decoding = 'async'
      if (idx === 0) {
        img.setAttribute('fetchpriority', 'high')
      } else {
        img.loading = 'lazy'
        img.setAttribute('fetchpriority', 'low')
      }
    })

    // Pick first meaningful text snippet for the Pages sidebar tab
    let snippet = ''
    const paras = sec.querySelectorAll<HTMLElement>('p, h1, h2, h3, h4, h5, h6')
    for (const p of paras) {
      const t = (p.textContent || '').replace(/\s+/g, ' ').trim()
      if (t) {
        snippet = t.length > 36 ? `${t.slice(0, 36)}…` : t
        break
      }
    }
    pageList.push({
      pageNum,
      snippet: snippet || (imgs.length > 0 ? `[图片页 · ${imgs.length} 张图]` : `第 ${pageNum} 页`),
      el: sec,
    })
  })

  // 3. Extract heading outline in document order
  const rawHeadings: Array<{ title: string; level: number; pageNum: number; el: HTMLElement }> = []
  const candidates = root.querySelectorAll<HTMLElement>('p, h1, h2, h3, h4, h5, h6')
  candidates.forEach((el) => {
    let level: number | null = null
    if (/^H[1-6]$/.test(el.tagName)) {
      level = Number(el.tagName[1])
    } else {
      for (const cls of Array.from(el.classList)) {
        const mapped = classToLevel.get(cls)
        if (mapped != null) {
          level = mapped
          break
        }
        const m = cls.match(/^docx_(?:heading|标题)[-_]?(\d+)$/i)
        if (m) {
          level = Number(m[1])
          break
        }
      }
    }
    if (level == null) return

    const title = (el.textContent || '').replace(/\s+/g, ' ').trim()
    if (!title) return

    const sec = el.closest<HTMLElement>('section.docx')
    const pageNum = sec ? sectionIndexMap.get(sec) || 1 : 1
    rawHeadings.push({ title, level, pageNum, el })
  })

  // Normalize indentation so documents starting at Heading 4/5 (e.g. Heading 4 + Heading 5)
  // align cleanly from the left edge instead of wasting horizontal sidebar space.
  const minLevel = rawHeadings.reduce((acc, h) => Math.min(acc, h.level), Infinity)
  const baseLevel = Number.isFinite(minLevel) ? minLevel : 1
  const normalizedHeadings: DocxHeadingItem[] = rawHeadings.map((h, i) => ({
    id: `docx-h-${i}`,
    title: h.title,
    level: h.level,
    indent: Math.min(4, Math.max(0, h.level - baseLevel)),
    pageNum: h.pageNum,
    el: h.el,
  }))

  pages.value = pageList
  headings.value = normalizedHeadings
  currentPage.value = 1
  activeHeadingId.value = normalizedHeadings[0]?.id || ''
  sidebarTab.value = normalizedHeadings.length > 0 ? 'outline' : 'pages'
}

function syncActiveFromScroll() {
  const container = viewerRef.value
  if (!container) return
  const scrollTop = container.scrollTop
  const containerRect = container.getBoundingClientRect()
  const anchorY = containerRect.top + 80

  // Sync current page
  if (pages.value.length > 0) {
    let bestPage = 1
    let bestDist = Infinity
    for (const p of pages.value) {
      const rect = p.el.getBoundingClientRect()
      const dist = Math.abs(rect.top - anchorY)
      if (dist < bestDist) {
        bestDist = dist
        bestPage = p.pageNum
      }
      if (rect.top > containerRect.bottom + 200) break
    }
    currentPage.value = bestPage
  }

  // Sync active heading (last heading above or near anchorY)
  if (headings.value.length > 0) {
    let activeId = headings.value[0].id
    for (const h of headings.value) {
      const rect = h.el.getBoundingClientRect()
      if (rect.top <= anchorY + 24) {
        activeId = h.id
      } else {
        break
      }
    }
    if (scrollTop < 16) {
      activeId = headings.value[0].id
    }
    activeHeadingId.value = activeId
  }
}

const supportsScrollEnd = typeof window !== 'undefined' && 'onscrollend' in window

function handleScroll() {
  if (!supportsScrollEnd) {
    if (scrollEndFallbackTimer != null) clearTimeout(scrollEndFallbackTimer)
    scrollEndFallbackTimer = globalThis.setTimeout(() => {
      handleScrollEnd()
    }, 100) as unknown as number
  }
}

function handleScrollEnd() {
  if (!isProgrammaticScroll) {
    syncActiveFromScroll()
  }
}

function scrollToTarget(el: HTMLElement, pageNum?: number, headingId?: string) {
  isProgrammaticScroll = true
  if (programmaticTimer != null) clearTimeout(programmaticTimer)
  if (pageNum != null) currentPage.value = pageNum
  if (headingId != null) activeHeadingId.value = headingId
  el.scrollIntoView({ behavior: 'auto', block: 'start' })
  programmaticTimer = window.setTimeout(() => {
    isProgrammaticScroll = false
  }, 220)
}

function jumpToHeading(item: DocxHeadingItem) {
  scrollToTarget(item.el, item.pageNum, item.id)
}

function jumpToPage(pageNum: number) {
  const clamped = Math.min(totalPages.value, Math.max(1, pageNum))
  const target = pages.value[clamped - 1]
  if (target) {
    scrollToTarget(target.el, clamped)
  }
}

function changeScale(delta: number) {
  scale.value = Math.min(2, Math.max(0.5, Number((scale.value + delta).toFixed(2))))
}

function resetScale() {
  scale.value = 1
}

async function loadDocx() {
  clearSearch()
  const gen = ++loadGeneration
  loading.value = true
  loadingHint.value = '正在下载文档...'
  errorMsg.value = ''
  headings.value = []
  pages.value = []
  outlineFilter.value = ''
  revokeCreatedBlobs()

  if (styleHostRef.value) styleHostRef.value.innerHTML = ''
  if (contentHostRef.value) contentHostRef.value.innerHTML = ''

  try {
    const buf = await fetchArrayBufferWithProgress(getRawFileUrl(props.meta.id), gen)
    if (gen !== loadGeneration) return

    loadingHint.value = '正在解析排版与章节目录...'
    await nextTick()
    if (!contentHostRef.value || !styleHostRef.value) return

    const wordDoc = await renderAsync(buf, contentHostRef.value, styleHostRef.value, {
      inWrapper: true,
      hideWrapperOnPrint: true,
      ignoreWidth: false,
      ignoreHeight: false,
      ignoreFonts: false,
      breakPages: true,
      ignoreLastRenderedPageBreak: false,
      useBase64URL: false,
      renderHeaders: true,
      renderFooters: true,
      renderFootnotes: true,
      renderEndnotes: true,
      className: 'docx',
    })
    if (gen !== loadGeneration) return

    collectBlobUrls(contentHostRef.value)
    extractOutlineAndPages(wordDoc, contentHostRef.value)
    loading.value = false
    await nextTick()
    runSearch(true)
  } catch (err: any) {
    if (gen !== loadGeneration || err?.message === 'aborted') return
    console.warn('Native DOCX rendering failed, falling back to PDF:', err)
    errorMsg.value = '原生渲染失败，正在切换至版式 PDF 视图...'
    emit('fallback-pdf')
  }
}

onMounted(() => {
  void loadDocx()
})

watch(() => props.meta.id, () => {
  void loadDocx()
})

onBeforeUnmount(() => {
  loadGeneration++
  if (scrollEndFallbackTimer != null) clearTimeout(scrollEndFallbackTimer)
  if (programmaticTimer != null) clearTimeout(programmaticTimer)
  revokeCreatedBlobs()
})
</script>

<template>
  <div class="h-full flex flex-col min-h-0">
    <!-- Secondary DOCX Toolbar -->
    <div class="h-11 shrink-0 bg-white border-b border-slate-200 px-3 flex items-center justify-between gap-2 text-xs z-10">
      <div class="flex items-center gap-1.5">
        <button
          type="button"
          class="inline-flex items-center gap-1.5 px-2 py-1.5 rounded-md transition-colors cursor-pointer"
          :class="sidebarOpen ? 'bg-slate-900 text-white' : 'text-slate-600 hover:bg-slate-100'"
          :aria-expanded="sidebarOpen"
          title="切换左侧章节目录"
          @click="sidebarOpen = !sidebarOpen"
        >
          <PanelLeft class="w-4 h-4" />
          <span class="hidden sm:inline">{{ hasHeadings ? '章节目录' : '页面导航' }}</span>
        </button>

        <template v-if="totalPages > 0">
          <div class="h-4 w-px bg-slate-200 mx-1" />
          <button
            type="button"
            class="p-1.5 rounded hover:bg-slate-100 disabled:opacity-40 cursor-pointer"
            :disabled="currentPage <= 1"
            aria-label="上一页"
            @click="jumpToPage(currentPage - 1)"
          >
            <ChevronLeft class="w-4 h-4" />
          </button>
          <span class="font-medium text-slate-700 tabular-nums">{{ currentPage }} / {{ totalPages }}</span>
          <button
            type="button"
            class="p-1.5 rounded hover:bg-slate-100 disabled:opacity-40 cursor-pointer"
            :disabled="currentPage >= totalPages"
            aria-label="下一页"
            @click="jumpToPage(currentPage + 1)"
          >
            <ChevronRight class="w-4 h-4" />
          </button>
        </template>
      </div>

      <div class="flex items-center gap-1.5">
        <span class="hidden md:inline text-[11px] text-emerald-700 bg-emerald-50 border border-emerald-200 rounded px-2 py-0.5">
          极速原生渲染
        </span>
        <button type="button" class="p-1.5 rounded hover:bg-slate-100 cursor-pointer" aria-label="缩小" @click="changeScale(-0.15)">
          <ZoomOut class="w-4 h-4" />
        </button>
        <span class="w-11 text-center font-medium text-slate-700 tabular-nums">{{ Math.round(scale * 100) }}%</span>
        <button type="button" class="p-1.5 rounded hover:bg-slate-100 cursor-pointer" aria-label="放大" @click="changeScale(0.15)">
          <ZoomIn class="w-4 h-4" />
        </button>
        <button
          v-if="scale !== 1"
          type="button"
          class="p-1.5 rounded hover:bg-slate-100 text-slate-500 cursor-pointer"
          title="重置缩放"
          @click="resetScale"
        >
          <RotateCcw class="w-3.5 h-3.5" />
        </button>
      </div>
    </div>

    <!-- Main Body: Collapsible Outline Sidebar + Fast Native DOCX Document -->
    <div class="flex-1 min-h-0 flex overflow-hidden">
      <aside
        v-if="sidebarOpen && !loading && !errorMsg"
        class="w-64 shrink-0 bg-white border-r border-slate-200 flex flex-col min-h-0"
        aria-label="Word 文档导航侧边栏"
      >
        <div class="shrink-0 p-2 border-b border-slate-100 flex items-center gap-1 bg-slate-50/70">
          <button
            type="button"
            class="flex-1 inline-flex items-center justify-center gap-1.5 py-1.5 px-2 rounded-md text-xs font-medium transition-colors cursor-pointer"
            :class="sidebarTab === 'outline' ? 'bg-white text-slate-900 shadow-xs border border-slate-200' : 'text-slate-500 hover:text-slate-800'"
            @click="sidebarTab = 'outline'"
          >
            <ListTree class="w-3.5 h-3.5" />
            <span>目录 ({{ headings.length }})</span>
          </button>
          <button
            type="button"
            class="flex-1 inline-flex items-center justify-center gap-1.5 py-1.5 px-2 rounded-md text-xs font-medium transition-colors cursor-pointer"
            :class="sidebarTab === 'pages' ? 'bg-white text-slate-900 shadow-xs border border-slate-200' : 'text-slate-500 hover:text-slate-800'"
            @click="sidebarTab = 'pages'"
          >
            <FileText class="w-3.5 h-3.5" />
            <span>页面 ({{ totalPages }})</span>
          </button>
        </div>

        <!-- Tab 1: Heading Outline -->
        <div v-if="sidebarTab === 'outline'" class="flex-1 min-h-0 flex flex-col">
          <div v-if="headings.length > 8" class="p-2 border-b border-slate-100">
            <div class="relative">
              <Search class="w-3.5 h-3.5 text-slate-400 absolute left-2.5 top-1/2 -translate-y-1/2 pointer-events-none" />
              <input
                v-model="outlineFilter"
                type="search"
                placeholder="筛选章节标题..."
                class="w-full pl-8 pr-2.5 py-1 text-xs rounded-md border border-slate-200 focus:border-slate-900 focus:outline-none"
              />
            </div>
          </div>

          <div class="flex-1 overflow-y-auto p-2 space-y-0.5">
            <div v-if="!hasHeadings" class="py-10 px-4 text-center space-y-2">
              <p class="text-xs text-slate-500">该文档未设置 Word 标题样式</p>
              <button
                v-if="totalPages > 0"
                type="button"
                class="inline-flex items-center gap-1 rounded-md bg-slate-100 px-2.5 py-1 text-xs font-medium text-slate-700 hover:bg-slate-200 cursor-pointer"
                @click="sidebarTab = 'pages'"
              >
                <FileText class="w-3.5 h-3.5" />
                <span>切换到页面导航</span>
              </button>
            </div>
            <div v-else-if="filteredHeadings.length === 0" class="py-8 text-center text-xs text-slate-400">
              无匹配章节
            </div>
            <button
              v-for="item in filteredHeadings"
              v-else
              :key="item.id"
              type="button"
              class="w-full flex items-center justify-between gap-2 rounded-md py-1.5 pr-2 text-left text-xs transition-colors cursor-pointer"
              :class="
                activeHeadingId === item.id
                  ? 'bg-slate-900 text-white font-medium'
                  : 'text-slate-700 hover:bg-slate-100'
              "
              :style="{ paddingLeft: `${item.indent * 12 + 10}px` }"
              :aria-current="activeHeadingId === item.id ? 'location' : undefined"
              :title="item.title"
              @click="jumpToHeading(item)"
            >
              <span class="truncate leading-5">{{ item.title }}</span>
              <span
                class="shrink-0 text-[11px] tabular-nums"
                :class="activeHeadingId === item.id ? 'text-slate-300' : 'text-slate-400'"
              >
                P{{ item.pageNum }}
              </span>
            </button>
          </div>
        </div>

        <!-- Tab 2: Page Quick Jump -->
        <div v-else class="flex-1 overflow-y-auto p-2 space-y-1.5 bg-slate-50/40">
          <button
            v-for="p in pages"
            :key="p.pageNum"
            type="button"
            class="w-full rounded-lg border p-2.5 text-left transition-all cursor-pointer"
            :class="
              p.pageNum === currentPage
                ? 'bg-slate-900 text-white border-slate-900 shadow-xs'
                : 'bg-white text-slate-700 border-slate-200 hover:border-slate-300 hover:bg-slate-50'
            "
            :aria-current="p.pageNum === currentPage ? 'page' : undefined"
            @click="jumpToPage(p.pageNum)"
          >
            <div class="flex items-center justify-between text-[11px] mb-1">
              <span class="font-semibold tabular-nums">第 {{ p.pageNum }} 页</span>
            </div>
            <p
              class="text-xs truncate"
              :class="p.pageNum === currentPage ? 'text-slate-200' : 'text-slate-500'"
            >
              {{ p.snippet }}
            </p>
          </button>
        </div>
      </aside>

      <!-- Document Viewport -->
      <div
        ref="viewerRef"
        class="flex-1 min-w-0 overflow-auto bg-slate-100 relative"
        @scroll.passive="handleScroll"
        @scrollend="handleScrollEnd"
      >
        <div v-if="loading" class="absolute inset-0 flex flex-col items-center justify-center gap-2 text-sm text-slate-500 bg-slate-100 z-10">
          <div class="w-6 h-6 rounded-full border-2 border-slate-300 border-t-slate-800 animate-spin" />
          <span>{{ loadingHint }}</span>
        </div>

        <div v-else-if="errorMsg" class="mx-auto mt-20 max-w-md rounded-xl bg-amber-50 border border-amber-200 p-4 text-xs text-amber-800">
          {{ errorMsg }}
        </div>

        <div ref="styleHostRef" class="hidden" />
        <div
          ref="contentHostRef"
          class="docx-stage"
          :style="{ zoom: scale }"
        />
      </div>
    </div>
  </div>
</template>

<style scoped>
.docx-stage :deep(.docx-wrapper) {
  background: transparent !important;
  padding: 20px 16px !important;
  display: flex;
  flex-direction: column;
  align-items: center;
  gap: 16px;
}

.docx-stage :deep(section.docx) {
  box-shadow: 0 2px 8px rgba(15, 23, 42, 0.1) !important;
  margin-bottom: 0 !important;
  border-radius: 2px;
}

.docx-stage :deep(section.docx-deferred-section) {
  content-visibility: auto;
  contain-intrinsic-size: auto 794px auto 1123px;
}

@supports not (content-visibility: auto) {
  .docx-stage :deep(section.docx-deferred-section) {
    contain: layout style paint;
  }
}
</style>
