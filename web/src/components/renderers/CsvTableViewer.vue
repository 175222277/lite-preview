<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref, shallowRef, watch } from 'vue'
import { Search, X } from 'lucide-vue-next'
import { getRawFileUrl, type FileMeta } from '@/api/client'
import type { SearchOptions, SearchStatus } from '@/types/search'
import { findTextMatches, type TextMatch } from '@/utils/textSearch'

const props = defineProps<{
  meta: FileMeta
  searchOptions?: SearchOptions
  searchActive?: boolean
}>()

const emit = defineEmits<{
  (e: 'error'): void
  (e: 'search-status', status: SearchStatus): void
}>()

const ROW_HEIGHT = 34
const OVERSCAN = 15

const loading = ref(true)
const errorMsg = ref('')
const headers = shallowRef<string[]>([])
const allRows = shallowRef<string[][]>([])
const colWidths = shallowRef<number[]>([])

const searchQuery = ref('')
const debouncedQuery = ref('')
let searchTimer: number | null = null

const scrollRef = ref<HTMLElement | null>(null)
const scrollTop = ref(0)
const viewportHeight = ref(600)
let resizeObserver: ResizeObserver | null = null
let abortCtrl: AbortController | null = null

function detectDelimiter(text: string): string {
  const firstLineEnd = text.search(/\r?\n/)
  const sample = firstLineEnd >= 0 ? text.slice(0, firstLineEnd) : text.slice(0, 2048)
  let inQuotes = false
  let commas = 0
  let semis = 0
  let tabs = 0
  for (let i = 0; i < sample.length; i++) {
    const ch = sample[i]
    if (ch === '"') {
      inQuotes = !inQuotes
    } else if (!inQuotes) {
      if (ch === ',') commas++
      else if (ch === ';') semis++
      else if (ch === '\t') tabs++
    }
  }
  if (commas > 0) return ','
  if (tabs >= 2) return '\t'
  if (semis >= 2) return ';'
  return ','
}

function parseCsv(text: string): string[][] {
  if (!text) return []
  const cleaned = text.charCodeAt(0) === 0xfeff ? text.slice(1) : text
  const delim = detectDelimiter(cleaned)
  const rows: string[][] = []
  let row: string[] = []
  let field = ''
  let inQuotes = false
  const len = cleaned.length

  for (let i = 0; i < len; i++) {
    const ch = cleaned[i]
    if (inQuotes) {
      if (ch === '"') {
        if (i + 1 < len && cleaned[i + 1] === '"') {
          field += '"'
          i++
        } else {
          inQuotes = false
        }
      } else {
        field += ch
      }
    } else if (ch === '"') {
      inQuotes = true
    } else if (ch === delim) {
      row.push(field)
      field = ''
    } else if (ch === '\r') {
      if (i + 1 < len && cleaned[i + 1] === '\n') {
        i++
      }
      row.push(field)
      rows.push(row)
      row = []
      field = ''
    } else if (ch === '\n') {
      row.push(field)
      rows.push(row)
      row = []
      field = ''
    } else {
      field += ch
    }
  }

  if (field.length > 0 || row.length > 0) {
    row.push(field)
    rows.push(row)
  }

  // Drop trailing completely empty line if present
  if (rows.length > 0) {
    const last = rows[rows.length - 1]
    if (last.length === 1 && last[0] === '') {
      rows.pop()
    }
  }
  return rows
}

function decodeBuffer(buf: ArrayBuffer): string {
  const bytes = new Uint8Array(buf)
  try {
    return new TextDecoder('utf-8', { fatal: true }).decode(bytes)
  } catch {
    return new TextDecoder('gb18030').decode(bytes)
  }
}

function computeColumnWidths(hdrs: string[], rows: string[][]): number[] {
  const sampleCount = Math.min(rows.length, 100)
  return hdrs.map((h, colIdx) => {
    let maxLen = h.length
    for (let r = 0; r < sampleCount; r++) {
      const val = rows[r]?.[colIdx]
      if (val && val.length > maxLen) {
        maxLen = val.length
      }
    }
    // Approximate width for CJK/ASCII mix, clamped between 90px and 320px
    return Math.min(320, Math.max(90, Math.round(maxLen * 11 + 28)))
  })
}

const filteredRows = computed(() => {
  const q = debouncedQuery.value.trim().toLowerCase()
  if (!q) return allRows.value
  return allRows.value.filter((row) =>
    row.some((cell) => cell && cell.toLowerCase().includes(q))
  )
})

const startIdx = computed(() => {
  return Math.max(0, Math.floor(scrollTop.value / ROW_HEIGHT) - OVERSCAN)
})

const endIdx = computed(() => {
  const visibleCount = Math.ceil(viewportHeight.value / ROW_HEIGHT) + OVERSCAN * 2
  return Math.min(filteredRows.value.length, startIdx.value + visibleCount)
})

const visibleRows = computed(() => {
  return filteredRows.value.slice(startIdx.value, endIdx.value)
})

const topSpacerHeight = computed(() => startIdx.value * ROW_HEIGHT)
const bottomSpacerHeight = computed(() => Math.max(0, (filteredRows.value.length - endIdx.value) * ROW_HEIGHT))
const totalTableWidth = computed(() => {
  return 64 + colWidths.value.reduce((sum, w) => sum + w, 0)
})

interface CsvCellMatch {
  rowIdx: number // -1 for header row, >= 0 for filteredRows index
  colIdx: number
  start: number
  end: number
}

interface CellHighlightSegment {
  text: string
  matched: boolean
  active: boolean
}

const csvMatches = shallowRef<CsvCellMatch[]>([])
const csvActiveIdx = ref(-1)

const cellMatchLookup = computed(() => {
  const map = new Map<string, Array<{ match: CsvCellMatch; globalIdx: number }>>()
  csvMatches.value.forEach((m, idx) => {
    const key = `${m.rowIdx}:${m.colIdx}`
    let arr = map.get(key)
    if (!arr) {
      arr = []
      map.set(key, arr)
    }
    arr.push({ match: m, globalIdx: idx })
  })
  return map
})

function getCellSegments(text: string, rowIdx: number, colIdx: number): CellHighlightSegment[] {
  const opts = props.searchOptions
  if (!opts?.query || !text) return [{ text, matched: false, active: false }]
  const list = cellMatchLookup.value.get(`${rowIdx}:${colIdx}`)
  if (!list || list.length === 0) return [{ text, matched: false, active: false }]

  const segs: CellHighlightSegment[] = []
  let cursor = 0
  for (const { match, globalIdx } of list) {
    const isActive = globalIdx === csvActiveIdx.value
    if (!opts.highlightAll && !isActive) continue
    if (match.start > cursor) {
      segs.push({ text: text.slice(cursor, match.start), matched: false, active: false })
    }
    segs.push({
      text: text.slice(match.start, match.end),
      matched: true,
      active: isActive,
    })
    cursor = match.end
  }
  if (cursor < text.length) {
    segs.push({ text: text.slice(cursor), matched: false, active: false })
  }
  return segs.length > 0 ? segs : [{ text, matched: false, active: false }]
}

function emitCsvSearchStatus() {
  const total = csvMatches.value.length
  emit('search-status', {
    supported: true,
    total,
    currentIndex: total > 0 && csvActiveIdx.value >= 0 ? csvActiveIdx.value + 1 : 0,
  })
}

function recomputeCsvMatches(resetActive: boolean) {
  const opts = props.searchOptions
  if (!opts?.query || loading.value || headers.value.length === 0) {
    csvMatches.value = []
    csvActiveIdx.value = -1
    emitCsvSearchStatus()
    return
  }

  const collected: CsvCellMatch[] = []
  headers.value.forEach((h, colIdx) => {
    if (!h) return
    for (const m of findTextMatches(h, opts)) {
      collected.push({ rowIdx: -1, colIdx, start: m.start, end: m.end })
    }
  })

  filteredRows.value.forEach((row, rIdx) => {
    for (let cIdx = 0; cIdx < headers.value.length; cIdx++) {
      const val = row[cIdx]
      if (!val) continue
      for (const m of findTextMatches(val, opts)) {
        collected.push({ rowIdx: rIdx, colIdx: cIdx, start: m.start, end: m.end })
      }
    }
  })

  csvMatches.value = collected
  if (collected.length === 0) {
    csvActiveIdx.value = -1
  } else if (resetActive || csvActiveIdx.value < 0) {
    csvActiveIdx.value = 0
    scrollToCsvMatch(0)
  } else {
    csvActiveIdx.value = Math.min(csvActiveIdx.value, collected.length - 1)
  }
  emitCsvSearchStatus()
}

function scrollToCsvMatch(idx: number) {
  const m = csvMatches.value[idx]
  const el = scrollRef.value
  if (!m || !el) return
  const targetTop = m.rowIdx < 0 ? 0 : Math.max(0, m.rowIdx * ROW_HEIGHT - viewportHeight.value * 0.35)
  let colOffset = 64
  for (let c = 0; c < m.colIdx; c++) {
    colOffset += colWidths.value[c] || 120
  }
  const targetLeft = Math.max(0, colOffset - el.clientWidth * 0.3)
  el.scrollTo({ top: targetTop, left: targetLeft, behavior: 'smooth' })
  scrollTop.value = targetTop
}

function searchNext() {
  const total = csvMatches.value.length
  if (total === 0) return
  csvActiveIdx.value = (csvActiveIdx.value + 1) % total
  scrollToCsvMatch(csvActiveIdx.value)
  emitCsvSearchStatus()
}

function searchPrev() {
  const total = csvMatches.value.length
  if (total === 0) return
  csvActiveIdx.value = (csvActiveIdx.value - 1 + total) % total
  scrollToCsvMatch(csvActiveIdx.value)
  emitCsvSearchStatus()
}

defineExpose({
  searchNext,
  searchPrev,
})

function handleScroll() {
  if (scrollRef.value) {
    scrollTop.value = scrollRef.value.scrollTop
  }
}

watch(searchQuery, (val) => {
  if (searchTimer !== null) clearTimeout(searchTimer)
  searchTimer = window.setTimeout(() => {
    debouncedQuery.value = val
    if (scrollRef.value) {
      scrollRef.value.scrollTop = 0
      scrollTop.value = 0
    }
  }, 150)
})

async function loadCsv() {
  abortCtrl?.abort()
  abortCtrl = new AbortController()
  loading.value = true
  errorMsg.value = ''
  headers.value = []
  allRows.value = []
  colWidths.value = []

  try {
    const res = await fetch(getRawFileUrl(props.meta.id), { signal: abortCtrl.signal })
    if (!res.ok) {
      throw new Error(`HTTP ${res.status}`)
    }
    const buf = await res.arrayBuffer()
    const text = decodeBuffer(buf)
    const parsed = parseCsv(text)
    if (parsed.length === 0) {
      headers.value = []
      allRows.value = []
      colWidths.value = []
      return
    }

    const colCount = parsed.reduce((max, r) => Math.max(max, r.length), parsed[0].length)
    const hdrs = Array.from({ length: colCount }, (_, i) => parsed[0][i] ?? `列 ${i + 1}`)
    const dataRows = parsed.slice(1)

    headers.value = hdrs
    allRows.value = dataRows
    colWidths.value = computeColumnWidths(hdrs, dataRows)
  } catch (err: any) {
    if (err?.name === 'AbortError') return
    errorMsg.value = err?.message || 'CSV 解析失败'
    emit('error')
  } finally {
    loading.value = false
  }
}

onMounted(() => {
  void loadCsv()
  if (typeof ResizeObserver !== 'undefined') {
    resizeObserver = new ResizeObserver((entries) => {
      for (const entry of entries) {
        viewportHeight.value = Math.max(200, entry.contentRect.height)
      }
    })
    if (scrollRef.value) {
      resizeObserver.observe(scrollRef.value)
      viewportHeight.value = Math.max(200, scrollRef.value.clientHeight)
    }
  }
})

watch(() => props.meta.id, () => {
  searchQuery.value = ''
  debouncedQuery.value = ''
  void loadCsv()
})

watch(scrollRef, (el, prev) => {
  if (prev) resizeObserver?.unobserve(prev)
  if (el) {
    resizeObserver?.observe(el)
    viewportHeight.value = Math.max(200, el.clientHeight)
  }
})

watch(
  () => [
    props.searchOptions?.query,
    props.searchOptions?.caseSensitive,
    props.searchOptions?.matchDiacritics,
    props.searchOptions?.wholeWord,
    filteredRows.value,
    loading.value,
  ],
  () => {
    recomputeCsvMatches(true)
  }
)

watch(
  () => props.searchOptions?.highlightAll,
  () => {
    emitCsvSearchStatus()
  }
)

onBeforeUnmount(() => {
  abortCtrl?.abort()
  resizeObserver?.disconnect()
  if (searchTimer !== null) clearTimeout(searchTimer)
})
</script>

<template>
  <div class="h-full w-full flex flex-col bg-white overflow-hidden">
    <!-- Status & search bar -->
    <div class="h-10 shrink-0 border-b border-slate-200 bg-slate-50 px-3 flex items-center justify-between gap-3 text-xs text-slate-600">
      <div class="flex items-center gap-2 shrink-0">
        <span class="font-medium text-slate-700">CSV 原生极速表格</span>
        <span v-if="!loading && headers.length > 0" class="text-slate-400">·</span>
        <span v-if="!loading && headers.length > 0">
          {{ allRows.length.toLocaleString() }} 行 × {{ headers.length }} 列
        </span>
        <span v-if="debouncedQuery.trim() && !loading" class="text-blue-600 font-medium">
          （匹配 {{ filteredRows.length.toLocaleString() }} 行）
        </span>
      </div>

      <div class="relative w-64 max-w-full">
        <Search class="w-3.5 h-3.5 text-slate-400 absolute left-2.5 top-1/2 -translate-y-1/2 pointer-events-none" />
        <input
          v-model="searchQuery"
          type="text"
          placeholder="搜索表格内容..."
          class="w-full rounded-md border border-slate-200 bg-white pl-8 pr-7 py-1 text-xs text-slate-700 placeholder:text-slate-400 focus:border-blue-400 focus:outline-none"
        />
        <button
          v-if="searchQuery"
          type="button"
          class="absolute right-2 top-1/2 -translate-y-1/2 text-slate-400 hover:text-slate-600 cursor-pointer"
          @click="searchQuery = ''"
        >
          <X class="w-3.5 h-3.5" />
        </button>
      </div>
    </div>

    <div v-if="loading" class="flex-1 flex items-center justify-center text-sm text-slate-500">
      正在解析 CSV 数据...
    </div>

    <div v-else-if="errorMsg" class="flex-1 flex items-center justify-center text-sm text-amber-700 bg-amber-50 p-6">
      原生表格渲染失败（{{ errorMsg }}），可点击右上角「切换版式 PDF 视图」使用 LibreOffice 渲染。
    </div>

    <div v-else-if="headers.length === 0" class="flex-1 flex items-center justify-center text-sm text-slate-400">
      空 CSV 文件
    </div>

    <div
      v-else
      ref="scrollRef"
      class="flex-1 min-h-0 overflow-auto relative"
      @scroll.passive="handleScroll"
    >
      <table
        class="border-collapse text-xs text-slate-800 table-fixed"
        :style="{ width: `${totalTableWidth}px` }"
      >
        <colgroup>
          <col style="width: 64px;" />
          <col
            v-for="(w, idx) in colWidths"
            :key="idx"
            :style="{ width: `${w}px` }"
          />
        </colgroup>
        <thead class="sticky top-0 z-10 bg-slate-100 shadow-[0_1px_0_0_#e2e8f0]">
          <tr class="h-[36px]">
            <th class="border-r border-slate-200 px-2 text-center font-medium text-slate-500 bg-slate-100 select-none">
              #
            </th>
            <th
              v-for="(h, idx) in headers"
              :key="idx"
              class="border-r border-slate-200 px-2.5 text-left font-semibold text-slate-700 truncate bg-slate-100"
              :title="h"
            >
              <template v-for="(seg, sIdx) in getCellSegments(h, -1, idx)" :key="sIdx">
                <mark
                  v-if="seg.matched"
                  class="rounded-[2px] px-0"
                  :class="seg.active ? 'bg-orange-600 text-white' : 'bg-yellow-300 text-slate-900'"
                >{{ seg.text }}</mark>
                <template v-else>{{ seg.text }}</template>
              </template>
            </th>
          </tr>
        </thead>
        <tbody>
          <tr v-if="topSpacerHeight > 0" aria-hidden="true">
            <td :colspan="headers.length + 1" :style="{ height: `${topSpacerHeight}px`, padding: 0, border: 0 }" />
          </tr>
          <tr
            v-for="(row, offset) in visibleRows"
            :key="startIdx + offset"
            class="h-[34px] border-b border-slate-100 hover:bg-blue-50/50"
          >
            <td class="border-r border-slate-200 px-2 text-center text-slate-400 bg-slate-50/70 select-none tabular-nums">
              {{ startIdx + offset + 1 }}
            </td>
            <td
              v-for="(_, colIdx) in headers"
              :key="colIdx"
              class="border-r border-slate-100 px-2.5 truncate"
              :title="row[colIdx] ?? ''"
            >
              <template v-for="(seg, sIdx) in getCellSegments(row[colIdx] ?? '', startIdx + offset, colIdx)" :key="sIdx">
                <mark
                  v-if="seg.matched"
                  class="rounded-[2px] px-0"
                  :class="seg.active ? 'bg-orange-600 text-white' : 'bg-yellow-300 text-slate-900'"
                >{{ seg.text }}</mark>
                <template v-else>{{ seg.text }}</template>
              </template>
            </td>
          </tr>
          <tr v-if="bottomSpacerHeight > 0" aria-hidden="true">
            <td :colspan="headers.length + 1" :style="{ height: `${bottomSpacerHeight}px`, padding: 0, border: 0 }" />
          </tr>
        </tbody>
      </table>
    </div>
  </div>
</template>
