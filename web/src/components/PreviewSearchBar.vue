<script setup lang="ts">
import { nextTick, onMounted, ref, watch } from 'vue'
import {
  Search,
  ChevronUp,
  ChevronDown,
  X,
  Highlighter,
  CaseSensitive,
  Languages,
  WholeWord,
  ScanText,
  FileText,
} from 'lucide-vue-next'
import type { SearchOptions, SearchStatus } from '@/types/search'

const props = defineProps<{
  open: boolean
  modelValue: SearchOptions
  status: SearchStatus
}>()

const emit = defineEmits<{
  (e: 'update:modelValue', value: SearchOptions): void
  (e: 'close'): void
  (e: 'next'): void
  (e: 'prev'): void
  (e: 'trigger-ocr'): void
  (e: 'switch-to-pdf'): void
}>()

const inputRef = ref<HTMLInputElement | null>(null)
const localQuery = ref(props.modelValue.query)
const isComposing = ref(false)
let debounceTimer: number | null = null

watch(
  () => props.modelValue.query,
  (val) => {
    if (!isComposing.value && val !== localQuery.value) {
      localQuery.value = val
    }
  }
)

watch(
  () => props.open,
  async (open) => {
    if (open) {
      await nextTick()
      inputRef.value?.focus()
      inputRef.value?.select()
    }
  }
)

function emitQueryImmediate(q: string) {
  if (debounceTimer !== null) {
    clearTimeout(debounceTimer)
    debounceTimer = null
  }
  emit('update:modelValue', { ...props.modelValue, query: q })
}

function onInput(e: Event) {
  const val = (e.target as HTMLInputElement).value
  localQuery.value = val
  if (isComposing.value) return
  if (debounceTimer !== null) clearTimeout(debounceTimer)
  debounceTimer = window.setTimeout(() => {
    emit('update:modelValue', { ...props.modelValue, query: val })
  }, 140)
}

function onCompositionEnd(e: CompositionEvent) {
  isComposing.value = false
  const val = (e.target as HTMLInputElement).value
  localQuery.value = val
  emitQueryImmediate(val)
}

function toggleOption(key: 'highlightAll' | 'caseSensitive' | 'matchDiacritics' | 'wholeWord') {
  emit('update:modelValue', {
    ...props.modelValue,
    [key]: !props.modelValue[key],
  })
}

function clearQuery() {
  localQuery.value = ''
  emitQueryImmediate('')
  inputRef.value?.focus()
}

function onKeydown(e: KeyboardEvent) {
  if (e.key === 'Enter') {
    e.preventDefault()
    if (localQuery.value !== props.modelValue.query) {
      emitQueryImmediate(localQuery.value)
    }
    if (e.shiftKey) {
      emit('prev')
    } else {
      emit('next')
    }
  } else if (e.key === 'Escape') {
    e.preventDefault()
    emit('close')
  }
}

onMounted(() => {
  if (props.open && !props.modelValue.query) {
    inputRef.value?.focus()
  }
})
</script>

<template>
  <div
    v-if="open"
    class="fixed sm:absolute top-16 sm:top-3 right-3 z-30 w-[calc(100vw-24px)] max-w-[440px] rounded-xl border border-slate-200 bg-white/95 backdrop-blur shadow-lg p-2.5 space-y-2 text-xs"
    role="search"
    aria-label="文档内文字检索"
  >
    <!-- Row 1: Search Input + Counter + Prev/Next + Close -->
    <div class="flex items-center gap-1.5">
      <div class="relative flex-1 min-w-0">
        <Search class="w-3.5 h-3.5 text-slate-400 absolute left-2.5 top-1/2 -translate-y-1/2 pointer-events-none" />
        <input
          ref="inputRef"
          :value="localQuery"
          type="text"
          placeholder="输入检索文字..."
          aria-label="检索关键词"
          class="w-full rounded-lg border border-slate-200 bg-white pl-8 pr-7 py-1.5 text-xs text-slate-900 placeholder:text-slate-400 focus:border-slate-900 focus:outline-none"
          @input="onInput"
          @compositionstart="isComposing = true"
          @compositionend="onCompositionEnd"
          @keydown="onKeydown"
        />
        <button
          v-if="localQuery"
          type="button"
          class="absolute right-2 top-1/2 -translate-y-1/2 text-slate-400 hover:text-slate-700 cursor-pointer"
          aria-label="清空检索"
          @click="clearQuery"
        >
          <X class="w-3.5 h-3.5" />
        </button>
      </div>

      <span
        class="shrink-0 min-w-[54px] text-center font-medium tabular-nums px-1.5 py-1 rounded bg-slate-100"
        :class="status.total > 0 ? 'text-slate-800' : 'text-slate-400'"
        aria-live="polite"
      >
        {{ status.total > 0 ? `${status.currentIndex} / ${status.total}` : modelValue.query ? '0 / 0' : '0' }}
      </span>

      <button
        type="button"
        class="p-1.5 rounded-md border border-slate-200 text-slate-700 hover:bg-slate-100 disabled:opacity-40 cursor-pointer"
        :disabled="status.total === 0"
        title="上一项 (Shift+Enter)"
        aria-label="上一项"
        @click="emit('prev')"
      >
        <ChevronUp class="w-3.5 h-3.5" />
      </button>

      <button
        type="button"
        class="p-1.5 rounded-md border border-slate-200 text-slate-700 hover:bg-slate-100 disabled:opacity-40 cursor-pointer"
        :disabled="status.total === 0"
        title="下一项 (Enter)"
        aria-label="下一项"
        @click="emit('next')"
      >
        <ChevronDown class="w-3.5 h-3.5" />
      </button>

      <button
        type="button"
        class="p-1.5 rounded-md text-slate-400 hover:text-slate-700 hover:bg-slate-100 cursor-pointer"
        title="关闭检索栏 (Esc)"
        aria-label="关闭检索栏"
        @click="emit('close')"
      >
        <X class="w-4 h-4" />
      </button>
    </div>

    <!-- Row 2: Match Mode Toggles -->
    <div class="flex flex-wrap items-center justify-between gap-1.5">
      <div class="flex flex-wrap items-center gap-1">
        <button
          type="button"
          class="inline-flex items-center gap-1 rounded-md border px-2 py-1 text-[11px] font-medium transition-colors cursor-pointer"
          :class="modelValue.highlightAll ? 'border-amber-300 bg-amber-50 text-amber-900' : 'border-slate-200 bg-white text-slate-600 hover:bg-slate-50'"
          :aria-pressed="modelValue.highlightAll"
          title="高亮显示所有匹配项"
          @click="toggleOption('highlightAll')"
        >
          <Highlighter class="w-3 h-3" />
          <span>全部高亮</span>
        </button>

        <button
          type="button"
          class="inline-flex items-center gap-1 rounded-md border px-2 py-1 text-[11px] font-medium transition-colors cursor-pointer"
          :class="modelValue.caseSensitive ? 'border-slate-900 bg-slate-900 text-white' : 'border-slate-200 bg-white text-slate-600 hover:bg-slate-50'"
          :aria-pressed="modelValue.caseSensitive"
          title="区分大小写"
          @click="toggleOption('caseSensitive')"
        >
          <CaseSensitive class="w-3.5 h-3.5" />
          <span>区分大小写</span>
        </button>

        <button
          type="button"
          class="inline-flex items-center gap-1 rounded-md border px-2 py-1 text-[11px] font-medium transition-colors cursor-pointer"
          :class="modelValue.matchDiacritics ? 'border-slate-900 bg-slate-900 text-white' : 'border-slate-200 bg-white text-slate-600 hover:bg-slate-50'"
          :aria-pressed="modelValue.matchDiacritics"
          title="精确匹配变音符号（如 café 与 cafe）"
          @click="toggleOption('matchDiacritics')"
        >
          <Languages class="w-3 h-3" />
          <span>变音符号</span>
        </button>

        <button
          type="button"
          class="inline-flex items-center gap-1 rounded-md border px-2 py-1 text-[11px] font-medium transition-colors cursor-pointer"
          :class="modelValue.wholeWord ? 'border-slate-900 bg-slate-900 text-white' : 'border-slate-200 bg-white text-slate-600 hover:bg-slate-50'"
          :aria-pressed="modelValue.wholeWord"
          title="全词匹配"
          @click="toggleOption('wholeWord')"
        >
          <WholeWord class="w-3.5 h-3.5" />
          <span>全词匹配</span>
        </button>
      </div>
    </div>

    <!-- Indexing / OCR / Unsupported Hints -->
    <div v-if="status.indexing" class="flex items-center gap-2 text-[11px] text-slate-500 bg-slate-50 rounded-md px-2 py-1">
      <div class="w-3 h-3 rounded-full border-2 border-slate-300 border-t-slate-700 animate-spin shrink-0" />
      <span>正在索引全文 {{ status.indexedPages || 0 }} / {{ status.totalPages || '?' }} 页...</span>
    </div>

    <div
      v-if="status.isScannedPdf"
      class="rounded-lg border px-2.5 py-2 text-[11px] space-y-1.5"
      :class="status.ocrStatus === 'error' ? 'bg-red-50 border-red-200 text-red-700' : 'bg-amber-50 border-amber-200 text-amber-900'"
    >
      <div class="flex items-center justify-between gap-2">
        <div class="flex items-center gap-1.5 font-medium">
          <ScanText class="w-3.5 h-3.5 shrink-0" />
          <span v-if="status.ocrStatus === 'running'">
            后端 OCR 识别中（{{ status.ocrCompletedPages || 0 }} / {{ status.ocrTotalPages || '?' }} 页）...
          </span>
          <span v-else-if="status.ocrStatus === 'done'">
            已完成图片扫描件 OCR 文字识别，可直接检索高亮
          </span>
          <span v-else-if="status.ocrStatus === 'error'">
            OCR 识别失败：{{ status.ocrError || '未知错误' }}
          </span>
          <span v-else-if="status.ocrAvailable === false || status.ocrStatus === 'unavailable'">
            检测到纯图片扫描件 PDF，服务端未启用 OCR 引擎
          </span>
          <span v-else>
            检测到纯图片扫描件 PDF（无内置文本层）
          </span>
        </div>

        <button
          v-if="status.ocrAvailable && status.ocrStatus !== 'running' && status.ocrStatus !== 'done'"
          type="button"
          class="shrink-0 rounded-md bg-slate-900 px-2 py-1 text-[11px] font-medium text-white hover:bg-slate-800 cursor-pointer"
          @click="emit('trigger-ocr')"
        >
          启用 OCR 识别
        </button>
      </div>
    </div>

    <div
      v-else-if="!status.supported || status.unsupportedHint"
      class="rounded-lg border border-amber-200 bg-amber-50 px-2.5 py-2 text-[11px] text-amber-900 flex items-center justify-between gap-2"
    >
      <span>{{ status.unsupportedHint || '当前格式暂不支持页内文字检索高亮' }}</span>
      <button
        v-if="status.canSwitchToPdf"
        type="button"
        class="shrink-0 inline-flex items-center gap-1 rounded-md bg-slate-900 px-2 py-1 text-[11px] font-medium text-white hover:bg-slate-800 cursor-pointer"
        @click="emit('switch-to-pdf')"
      >
        <FileText class="w-3 h-3" />
        <span>切换版式 PDF 视图</span>
      </button>
    </div>
  </div>
</template>
