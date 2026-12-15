<script setup lang="ts">
import { onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { getRawFileUrl, type FileMeta } from '@/api/client'

const props = defineProps<{
  meta: FileMeta
}>()

const SHIKI_MAX_BYTES = 500 * 1024
const FULL_LOAD_MAX_BYTES = 10 * 1024 * 1024

const loading = ref(true)
const errorMsg = ref('')
const truncatedNotice = ref('')
const highlightedHtml = ref('')
const useMonaco = ref(false)
const monacoContainer = ref<HTMLElement | null>(null)
let monacoEditor: any = null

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
    } else {
      useMonaco.value = true
      loading.value = false
      const monaco = await import('monaco-editor')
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
      }
    }
  } catch (err: any) {
    errorMsg.value = err?.message || '代码加载失败'
    loading.value = false
  }
}

onMounted(loadCode)
watch(() => props.meta.id, loadCode)
onBeforeUnmount(() => {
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
    <div v-else class="flex-1 overflow-auto p-5 text-sm leading-relaxed" v-html="highlightedHtml" />
  </div>
</template>
