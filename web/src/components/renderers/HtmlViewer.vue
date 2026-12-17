<script setup lang="ts">
import { onMounted, ref, watch } from 'vue'
import { getRawFileUrl, type FileMeta } from '@/api/client'

const props = defineProps<{
  meta: FileMeta
}>()

const emit = defineEmits<{
  (e: 'fallback-code'): void
}>()

const MAX_HTML_BYTES = 5 * 1024 * 1024

const SANDBOX_CSP = [
  "default-src 'none'",
  "script-src 'unsafe-inline' 'unsafe-eval' blob: data:",
  "style-src 'unsafe-inline' blob: data:",
  'img-src data: blob: https: http:',
  'font-src data: blob:',
  'media-src data: blob:',
  'child-src blob:',
  "object-src 'none'",
  "base-uri 'none'",
].join('; ')

const srcdoc = ref('')
const loading = ref(true)
const errorMsg = ref('')
const oversized = ref(false)

function injectSandboxCsp(rawHtml: string): string {
  const cspMeta = `<meta http-equiv="Content-Security-Policy" content="${SANDBOX_CSP}">`
  const tokenRegex = /<!--[\s\S]*?-->|<head\b[^>]*>|<html\b[^>]*>/gi
  let htmlTagEnd = -1

  for (let match = tokenRegex.exec(rawHtml); match !== null; match = tokenRegex.exec(rawHtml)) {
    const token = match[0]
    if (token.startsWith('<!--')) continue
    if (/^<head\b/i.test(token)) {
      const insertPos = match.index + token.length
      return rawHtml.slice(0, insertPos) + cspMeta + rawHtml.slice(insertPos)
    }
    if (htmlTagEnd === -1 && /^<html\b/i.test(token)) {
      htmlTagEnd = match.index + token.length
    }
  }

  if (htmlTagEnd !== -1) {
    return rawHtml.slice(0, htmlTagEnd) + `<head>${cspMeta}</head>` + rawHtml.slice(htmlTagEnd)
  }

  return `<!doctype html><html><head><meta charset="utf-8">${cspMeta}</head><body>${rawHtml}</body></html>`
}

async function loadHtml() {
  loading.value = true
  errorMsg.value = ''
  oversized.value = false
  srcdoc.value = ''

  if (props.meta.size > MAX_HTML_BYTES) {
    oversized.value = true
    loading.value = false
    return
  }

  try {
    const res = await fetch(getRawFileUrl(props.meta.id))
    if (!res.ok) throw new Error(`加载 HTML 失败 (HTTP ${res.status})`)
    const htmlText = await res.text()
    srcdoc.value = injectSandboxCsp(htmlText)
  } catch (err: any) {
    errorMsg.value = err?.message || 'HTML 加载失败'
  } finally {
    loading.value = false
  }
}

onMounted(loadHtml)
watch(() => props.meta.id, loadHtml)
</script>

<template>
  <div class="h-full w-full flex flex-col bg-slate-50">
    <div v-if="loading" class="flex-1 flex items-center justify-center text-sm text-slate-500">
      正在受限沙箱中渲染网页...
    </div>

    <div v-else-if="oversized" class="flex-1 flex flex-col items-center justify-center p-6 text-center gap-3">
      <p class="text-sm text-slate-700">HTML 文件超过 5MB，为避免页面卡顿已跳过网页渲染。</p>
      <button
        type="button"
        class="rounded-lg bg-slate-900 px-4 py-2 text-xs font-medium text-white hover:bg-slate-800 cursor-pointer"
        @click="emit('fallback-code')"
      >
        切换源码视图
      </button>
    </div>

    <div v-else-if="errorMsg" class="flex-1 flex items-center justify-center text-sm text-red-600">
      {{ errorMsg }}
    </div>

    <iframe
      v-else
      sandbox="allow-scripts allow-forms"
      referrerpolicy="no-referrer"
      allow="camera 'none'; microphone 'none'; geolocation 'none'"
      :srcdoc="srcdoc"
      class="w-full flex-1 border-0 bg-white"
      title="Sandboxed HTML Preview"
    />
  </div>
</template>
