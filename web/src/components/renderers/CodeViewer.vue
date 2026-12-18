<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { getRawFileUrl, type FileMeta } from '@/api/client'
import { useDomSearch } from '@/composables/useDomSearch'
import type { SearchOptions, SearchStatus } from '@/types/search'
import { findTextMatches, type TextMatch } from '@/utils/textSearch'

const props = defineProps<{
  meta: FileMeta
  searchOptions?: SearchOptions
  searchActive?: boolean
}>()

const emit = defineEmits<{
  (e: 'search-status', status: SearchStatus): void
}>()

const SHIKI_MAX_BYTES = 500 * 1024
const FULL_LOAD_MAX_BYTES = 10 * 1024 * 1024

const loading = ref(true)
const errorMsg = ref('')
const truncatedNotice = ref('')
const highlightedHtml = ref('')
const useMonaco = ref(false)
const monacoContainer = ref<HTMLElement | null>(null)
const shikiContainer = ref<HTMLElement | null>(null)
let monacoApi: typeof import('monaco-editor') | null = null
let monacoEditor: any = null
let monacoDecorations: any = null
let monacoMatches: TextMatch[] = []
let monacoActiveIdx = -1
let monacoLastSig = ''

const shikiReady = computed(() => !loading.value && !errorMsg.value && !useMonaco.value && Boolean(highlightedHtml.value))
const { runSearch: runShikiSearch, clearSearch: clearShikiSearch, searchNext: shikiNext, searchPrev: shikiPrev } = useDomSearch({
  containerRef: shikiContainer,
  scrollHostRef: shikiContainer,
  ready: shikiReady,
  getSearchOptions: () => props.searchOptions,
  emitStatus: (st) => {
    if (!useMonaco.value) emit('search-status', st)
  },
})

function updateMonacoDecorations() {
  if (!monacoEditor || !monacoApi) return
  const model = monacoEditor.getModel()
  if (!model) return
  const opts = props.searchOptions
  const showAll = opts?.highlightAll ?? true

  const decs: any[] = []
  monacoMatches.forEach((m, idx) => {
    const isActive = idx === monacoActiveIdx
    if (!showAll && !isActive) return
    const startPos = model.getPositionAt(m.start)
    const endPos = model.getPositionAt(m.end)
    decs.push({
      range: new monacoApi!.Range(startPos.lineNumber, startPos.column, endPos.lineNumber, endPos.column),
      options: {
        inlineClassName: isActive ? 'monaco-hl-active' : 'monaco-hl-all',
        overviewRuler: {
          color: isActive ? '#ea580c' : '#facc15',
          position: monacoApi!.editor.OverviewRulerLane.Center,
        },
      },
    })
  })

  if (monacoDecorations) {
    monacoDecorations.set(decs)
  } else {
    monacoDecorations = monacoEditor.createDecorationsCollection(decs)
  }
}

function emitMonacoStatus() {
  emit('search-status', {
    supported: true,
    total: monacoMatches.length,
    currentIndex: monacoMatches.length > 0 && monacoActiveIdx >= 0 ? monacoActiveIdx + 1 : 0,
  })
}

function revealMonacoMatch(idx: number) {
  if (!monacoEditor || !monacoApi) return
  const model = monacoEditor.getModel()
  const m = monacoMatches[idx]
  if (!model || !m) return
  const startPos = model.getPositionAt(m.start)
  const endPos = model.getPositionAt(m.end)
  monacoEditor.revealRangeInCenter(
    new monacoApi.Range(startPos.lineNumber, startPos.column, endPos.lineNumber, endPos.column)
  )
}

function runMonacoSearch() {
  if (!useMonaco.value || !monacoEditor) return
  const model = monacoEditor.getModel()
  const opts = props.searchOptions
  if (!model || !opts || !opts.query) {
    monacoMatches = []
    monacoActiveIdx = -1
    monacoLastSig = ''
    monacoDecorations?.clear()
    emitMonacoStatus()
    return
  }

  const sig = JSON.stringify([opts.query, opts.caseSensitive, opts.matchDiacritics, opts.wholeWord])
  if (sig !== monacoLastSig) {
    monacoLastSig = sig
    monacoMatches = findTextMatches(model.getValue(), opts)
    monacoActiveIdx = monacoMatches.length > 0 ? 0 : -1
    updateMonacoDecorations()
    if (monacoActiveIdx >= 0) revealMonacoMatch(monacoActiveIdx)
  } else {
    updateMonacoDecorations()
  }
  emitMonacoStatus()
}

function searchNext() {
  if (useMonaco.value) {
    if (monacoMatches.length === 0) return
    monacoActiveIdx = (monacoActiveIdx + 1) % monacoMatches.length
    updateMonacoDecorations()
    revealMonacoMatch(monacoActiveIdx)
    emitMonacoStatus()
    return
  }
  shikiNext()
}

function searchPrev() {
  if (useMonaco.value) {
    if (monacoMatches.length === 0) return
    monacoActiveIdx = (monacoActiveIdx - 1 + monacoMatches.length) % monacoMatches.length
    updateMonacoDecorations()
    revealMonacoMatch(monacoActiveIdx)
    emitMonacoStatus()
    return
  }
  shikiPrev()
}

defineExpose({
  searchNext,
  searchPrev,
})

function guessLang(filename: string): string {
  const ext = filename.toLowerCase().split('.').pop() || ''
  const map: Record<string, string> = {
    js: 'javascript', mjs: 'javascript', cjs: 'javascript', jsx: 'jsx',
    ts: 'typescript', tsx: 'tsx', vue: 'vue',
    go: 'go', py: 'python', java: 'java', kt: 'kotlin', rs: 'rust',
    c: 'c', h: 'c', cpp: 'cpp', hpp: 'cpp', cs: 'csharp', rb: 'ruby', php: 'php',
    json: 'json', jsonl: 'json', yaml: 'yaml', yml: 'yaml', toml: 'toml',
    xml: 'xml', html: 'html', htm: 'html', css: 'css', scss: 'scss',
    sql: 'sql', sh: 'bash', bash: 'bash', zsh: 'bash', ps1: 'powershell',
    dockerfile: 'dockerfile', md: 'markdown', diff: 'diff',
  }
  return map[ext] || 'plaintext'
}

async function fetchTextContent(): Promise<string> {
  const url = getRawFileUrl(props.meta.id)
  if (props.meta.size > FULL_LOAD_MAX_BYTES) {
    // Load head 256KB + tail 256KB via HTTP Range
    const headRes = await fetch(url, { headers: { Range: 'bytes=0-262143' } })
    const headText = await headRes.text()
    const tailStart = Math.max(0, props.meta.size - 262144)
    const tailRes = await fetch(url, { headers: { Range: `bytes=${tailStart}-${props.meta.size - 1}` } })
    const tailText = await tailRes.text()
    truncatedNotice.value = '文件超过 10MB，当前仅展示首尾各 256KB 片段，完整内容请点击右上角下载原文件。'
    return `${headText}\n\n/* ... 已省略中间超大内容 ... */\n\n${tailText}`
  }
  const res = await fetch(url)
  if (!res.ok) throw new Error(`加载文本失败 (HTTP ${res.status})`)
  return res.text()
}

async function loadCode() {
  clearShikiSearch()
  monacoMatches = []
  monacoActiveIdx = -1
  monacoLastSig = ''
  monacoDecorations?.clear()
  monacoDecorations = null
  loading.value = true
  errorMsg.value = ''
  truncatedNotice.value = ''
  highlightedHtml.value = ''
  monacoEditor?.dispose()
  monacoEditor = null

  try {
    const content = await fetchTextContent()
    const lang = guessLang(props.meta.filename)

    if (props.meta.size <= SHIKI_MAX_BYTES) {
      useMonaco.value = false
      const { codeToHtml } = await import('shiki/bundle/web')
      try {
        highlightedHtml.value = await codeToHtml(content, {
          lang: lang === 'plaintext' ? 'text' : lang,
          theme: 'github-light',
        })
      } catch {
        highlightedHtml.value = await codeToHtml(content, {
          lang: 'text',
          theme: 'github-light',
        })
      }
      loading.value = false
      await nextTick()
      runShikiSearch(true)
    } else {
      useMonaco.value = true
      loading.value = false
      const monaco = await import('monaco-editor')
      monacoApi = monaco
      await new Promise((r) => setTimeout(r, 0))
      if (monacoContainer.value) {
        monacoEditor = monaco.editor.create(monacoContainer.value, {
          value: content,
          language: lang,
          readOnly: true,
          automaticLayout: true,
          minimap: { enabled: false },
          scrollBeyondLastLine: false,
          fontSize: 13,
        })
        runMonacoSearch()
      }
    }
  } catch (err: any) {
    errorMsg.value = err?.message || '代码加载失败'
    loading.value = false
  }
}

onMounted(loadCode)
watch(() => props.meta.id, loadCode)
watch(
  () => [
    props.searchOptions?.query,
    props.searchOptions?.highlightAll,
    props.searchOptions?.caseSensitive,
    props.searchOptions?.matchDiacritics,
    props.searchOptions?.wholeWord,
  ],
  () => {
    if (useMonaco.value) runMonacoSearch()
  }
)
onBeforeUnmount(() => {
  monacoDecorations?.clear()
  monacoEditor?.dispose()
})
</script>

<template>
  <div class="h-full flex flex-col bg-white">
    <div v-if="truncatedNotice" class="px-4 py-2 bg-amber-50 border-b border-amber-200 text-xs text-amber-800">
      {{ truncatedNotice }}
    </div>
    <div v-if="loading" class="flex-1 flex items-center justify-center text-sm text-slate-500">
      正在加载代码视图...
    </div>
    <div v-else-if="errorMsg" class="flex-1 flex items-center justify-center text-sm text-red-600">
      {{ errorMsg }}
    </div>
    <div v-else-if="useMonaco" ref="monacoContainer" class="flex-1 w-full" />
    <div v-else ref="shikiContainer" class="flex-1 overflow-auto p-5 text-sm leading-relaxed" v-html="highlightedHtml" />
  </div>
</template>
