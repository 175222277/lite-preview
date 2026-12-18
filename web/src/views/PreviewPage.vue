<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { fetchFileMeta, type FileMeta } from '@/api/client'
import { resolveRenderer } from '@/registry/renderers'
import TopToolbar from '@/components/TopToolbar.vue'
import PreviewSearchBar from '@/components/PreviewSearchBar.vue'
import WatermarkLayer from '@/components/WatermarkLayer.vue'
import {
  createDefaultSearchOptions,
  createDefaultSearchStatus,
  type SearchOptions,
  type SearchStatus,
} from '@/types/search'

const props = defineProps<{
  id?: string
  embedded?: boolean
}>()

const route = useRoute()
const router = useRouter()

const effectiveId = computed(() => props.id || String(route.params.id || ''))
const meta = ref<FileMeta | null>(null)
const loading = ref(true)
const errorMsg = ref('')
const excelAsPdf = ref(false)
const docxAsPdf = ref(false)
const htmlAsCode = ref(false)
const forcePdfFallback = ref(false)
const rendererRef = ref<any>(null)

function readQueryString(val: unknown): string {
  if (typeof val === 'string') return val.trim()
  if (Array.isArray(val) && typeof val[0] === 'string') return val[0].trim()
  return ''
}

function readQueryBool(val: unknown, fallback: boolean): boolean {
  const s = readQueryString(val).toLowerCase()
  if (s === 'true' || s === '1') return true
  if (s === 'false' || s === '0') return false
  return fallback
}

function parseInitialSearchFromRoute(): SearchOptions {
  return createDefaultSearchOptions({
    query: readQueryString(route.query.highlight),
    highlightAll: readQueryBool(route.query.highlightAll, true),
    caseSensitive: readQueryBool(route.query.caseSensitive, false),
    matchDiacritics: readQueryBool(route.query.matchDiacritics, false),
    wholeWord: readQueryBool(route.query.wholeWord, false),
  })
}

const searchOptions = ref<SearchOptions>(parseInitialSearchFromRoute())
const searchOpen = ref(Boolean(searchOptions.value.query))
const searchStatus = ref<SearchStatus>(createDefaultSearchStatus())

const SEARCHABLE_MODES = new Set([
  'pdf',
  'office_pdf',
  'docx',
  'code',
  'markdown',
  'excel',
  'html',
  'email',
])

const effectiveMode = computed(() => {
  if (!meta.value) return ''
  if (meta.value.mode === 'excel' && excelAsPdf.value) return 'office_pdf'
  if (meta.value.mode === 'docx' && (docxAsPdf.value || forcePdfFallback.value)) return 'office_pdf'
  if (meta.value.mode === 'psd' && forcePdfFallback.value) return 'office_pdf'
  if (meta.value.mode === 'html' && htmlAsCode.value) return 'code'
  return meta.value.mode
})

const useSinglePageExcelPdf = computed(() => {
  if (!meta.value || meta.value.mode !== 'excel' || !excelAsPdf.value) return false
  const isCsv = meta.value.filename.toLowerCase().endsWith('.csv') || meta.value.mime === 'text/csv'
  // Avoid LibreOffice singlePage=true hang/OOM on large spreadsheets or multi-thousand-row CSVs
  return isCsv ? meta.value.size <= 100 * 1024 : meta.value.size <= 512 * 1024
})

const activeRenderer = computed(() => {
  if (!meta.value) return null
  if (meta.value.mode === 'excel' && excelAsPdf.value) {
    return resolveRenderer('office_pdf')
  }
  if (meta.value.mode === 'docx' && (docxAsPdf.value || forcePdfFallback.value)) {
    return resolveRenderer('office_pdf')
  }
  if (meta.value.mode === 'psd' && forcePdfFallback.value) {
    return resolveRenderer('office_pdf')
  }
  if (meta.value.mode === 'html' && htmlAsCode.value) {
    return resolveRenderer('code')
  }
  return resolveRenderer(meta.value.mode)
})

async function loadMeta() {
  if (!effectiveId.value) return
  loading.value = true
  errorMsg.value = ''
  excelAsPdf.value = false
  docxAsPdf.value = false
  htmlAsCode.value = false
  forcePdfFallback.value = false
  searchStatus.value = createDefaultSearchStatus()
  try {
    meta.value = await fetchFileMeta(effectiveId.value)
  } catch (err: any) {
    errorMsg.value = err?.message || '无法加载文件元数据'
    meta.value = null
  } finally {
    loading.value = false
  }
}

function handleGlobalKeydown(e: KeyboardEvent) {
  if ((e.ctrlKey || e.metaKey) && e.key.toLowerCase() === 'f') {
    e.preventDefault()
    searchOpen.value = true
  } else if (e.key === 'F3' && searchOpen.value) {
    e.preventDefault()
    if (e.shiftKey) {
      rendererRef.value?.searchPrev?.()
    } else {
      rendererRef.value?.searchNext?.()
    }
  }
}

watch(effectiveMode, (mode) => {
  if (mode && !SEARCHABLE_MODES.has(mode)) {
    searchStatus.value = {
      supported: false,
      unsupportedHint: '当前文件格式暂不支持页内文字检索高亮',
      total: 0,
      currentIndex: 0,
    }
  } else {
    searchStatus.value = createDefaultSearchStatus()
  }
})

watch(
  () => [
    route.query.highlight,
    route.query.highlightAll,
    route.query.caseSensitive,
    route.query.matchDiacritics,
    route.query.wholeWord,
  ],
  () => {
    const next = parseInitialSearchFromRoute()
    searchOptions.value = next
    if (next.query) searchOpen.value = true
  }
)

let prevHtmlOverflow = ''
let prevBodyOverflow = ''
let lockedViewportScroll = false

function syncViewportScrollLock() {
  if (typeof document === 'undefined') return
  if (!props.embedded && !lockedViewportScroll) {
    prevHtmlOverflow = document.documentElement.style.overflow
    prevBodyOverflow = document.body.style.overflow
    document.documentElement.style.overflow = 'hidden'
    document.body.style.overflow = 'hidden'
    lockedViewportScroll = true
  } else if (props.embedded && lockedViewportScroll) {
    document.documentElement.style.overflow = prevHtmlOverflow
    document.body.style.overflow = prevBodyOverflow
    lockedViewportScroll = false
  }
}

onMounted(() => {
  syncViewportScrollLock()
  void loadMeta()
  window.addEventListener('keydown', handleGlobalKeydown)
})
watch(() => props.embedded, syncViewportScrollLock)
watch(effectiveId, loadMeta)
onBeforeUnmount(() => {
  window.removeEventListener('keydown', handleGlobalKeydown)
  if (lockedViewportScroll && typeof document !== 'undefined') {
    document.documentElement.style.overflow = prevHtmlOverflow
    document.body.style.overflow = prevBodyOverflow
    lockedViewportScroll = false
  }
})
</script>

<template>
  <div
    class="min-h-0 flex flex-col bg-slate-100 relative overflow-clip"
    :class="embedded ? 'h-full' : 'h-dvh'"
  >
    <TopToolbar
      v-if="meta && !embedded"
      :meta="meta"
      :excel-as-pdf="excelAsPdf"
      :docx-as-pdf="docxAsPdf || forcePdfFallback"
      :html-as-code="htmlAsCode"
      :show-back="false"
      :search-open="searchOpen"
      :search-count="searchStatus.total"
      :search-index="searchStatus.currentIndex"
      @toggle-excel-pdf="excelAsPdf = !excelAsPdf"
      @toggle-docx-pdf="docxAsPdf = !(docxAsPdf || forcePdfFallback); forcePdfFallback = false"
      @toggle-html-code="htmlAsCode = !htmlAsCode"
      @toggle-search="searchOpen = !searchOpen"
    />

    <main class="flex-1 min-h-0 relative overflow-clip">
      <PreviewSearchBar
        v-if="meta"
        v-model="searchOptions"
        :open="searchOpen"
        :status="searchStatus"
        @close="searchOpen = false"
        @next="rendererRef?.searchNext?.()"
        @prev="rendererRef?.searchPrev?.()"
        @trigger-ocr="rendererRef?.triggerOcr?.()"
        @switch-to-pdf="excelAsPdf = true"
      />
      <div class="absolute inset-0 flex flex-col min-h-0">
        <div v-if="loading" class="h-full flex items-center justify-center text-sm text-slate-500">
          正在加载预览会话...
        </div>

        <div v-else-if="errorMsg || !meta" class="h-full flex flex-col items-center justify-center p-6 text-center">
          <p class="text-sm font-medium text-red-600">{{ errorMsg || '文件不存在或已过期' }}</p>
          <button
            v-if="!embedded"
            type="button"
            class="mt-4 rounded-lg bg-slate-900 px-4 py-2 text-xs font-medium text-white cursor-pointer"
            @click="router.push('/')"
          >
            返回上传页
          </button>
        </div>

        <Suspense v-else>
          <component
            :is="activeRenderer"
            ref="rendererRef"
            class="flex-1 min-h-0"
            :meta="meta"
            :single-page="useSinglePageExcelPdf"
            :use-pdf-endpoint="meta.mode === 'office_pdf' || (meta.mode === 'excel' && excelAsPdf) || (meta.mode === 'docx' && (docxAsPdf || forcePdfFallback)) || (meta.mode === 'psd' && forcePdfFallback)"
            :search-options="searchOptions"
            :search-active="searchOpen || Boolean(searchOptions.query)"
            @fallback-pdf="forcePdfFallback = true"
            @fallback-code="htmlAsCode = true"
            @search-status="(st: SearchStatus) => (searchStatus = st)"
          />
          <template #fallback>
            <div class="h-full flex items-center justify-center text-sm text-slate-500">
              正在按需加载渲染引擎...
            </div>
          </template>
        </Suspense>
      </div>
    </main>

    <WatermarkLayer v-if="meta?.watermark && !embedded" :text="meta.watermark" />
  </div>
</template>
