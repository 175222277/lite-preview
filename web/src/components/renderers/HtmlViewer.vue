<script setup lang="ts">
import { onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { getRawFileUrl, type FileMeta } from '@/api/client'
import type { SearchOptions, SearchStatus } from '@/types/search'
import { injectSandboxCsp } from '@/utils/htmlSandboxBridge'

const props = defineProps<{
  meta: FileMeta
  searchOptions?: SearchOptions
  searchActive?: boolean
}>()

const emit = defineEmits<{
  (e: 'fallback-code'): void
  (e: 'search-status', status: SearchStatus): void
}>()

const MAX_HTML_BYTES = 5 * 1024 * 1024

const srcdoc = ref('')
const loading = ref(true)
const errorMsg = ref('')
const oversized = ref(false)
const iframeRef = ref<HTMLIFrameElement | null>(null)
const iframeLoaded = ref(false)
let channelToken = ''
let currentTotal = 0
let currentIdx = 0

async function loadHtml() {
  loading.value = true
  errorMsg.value = ''
  oversized.value = false
  iframeLoaded.value = false
  srcdoc.value = ''
  currentTotal = 0
  currentIdx = 0
  channelToken = `${Date.now()}-${Math.random().toString(36).slice(2)}`

  if (props.meta.size > MAX_HTML_BYTES) {
    oversized.value = true
    loading.value = false
    emit('search-status', { supported: false, unsupportedHint: '超大 HTML 文件请切换源码视图后检索', total: 0, currentIndex: 0 })
    return
  }

  try {
    const res = await fetch(getRawFileUrl(props.meta.id))
    if (!res.ok) throw new Error(`加载 HTML 失败 (HTTP ${res.status})`)
    const htmlText = await res.text()
    srcdoc.value = injectSandboxCsp(htmlText, channelToken)
    emit('search-status', { supported: true, total: 0, currentIndex: 0 })
  } catch (err: any) {
    errorMsg.value = err?.message || 'HTML 加载失败'
  } finally {
    loading.value = false
  }
}

function postSearchToIframe() {
  if (!iframeLoaded.value || !iframeRef.value?.contentWindow || !channelToken) return
  iframeRef.value.contentWindow.postMessage(
    {
      type: 'lp-search',
      token: channelToken,
      options: props.searchOptions ? { ...props.searchOptions } : { query: '' },
    },
    '*'
  )
}

function onIframeLoad() {
  iframeLoaded.value = true
  postSearchToIframe()
}

function onWindowMessage(ev: MessageEvent) {
  if (ev.source !== iframeRef.value?.contentWindow) return
  const d = ev.data
  if (!d || d.token !== channelToken || d.type !== 'lp-search-result') return
  currentTotal = Number(d.total) || 0
  currentIdx = Number(d.currentIndex) || 0
  emit('search-status', {
    supported: true,
    total: currentTotal,
    currentIndex: currentIdx,
  })
}

function searchNext() {
  if (!iframeLoaded.value || !iframeRef.value?.contentWindow || currentTotal === 0) return
  iframeRef.value.contentWindow.postMessage(
    {
      type: 'lp-search-step',
      token: channelToken,
      delta: 1,
      highlightAll: props.searchOptions?.highlightAll ?? true,
    },
    '*'
  )
}

function searchPrev() {
  if (!iframeLoaded.value || !iframeRef.value?.contentWindow || currentTotal === 0) return
  iframeRef.value.contentWindow.postMessage(
    {
      type: 'lp-search-step',
      token: channelToken,
      delta: -1,
      highlightAll: props.searchOptions?.highlightAll ?? true,
    },
    '*'
  )
}

defineExpose({
  searchNext,
  searchPrev,
})

onMounted(() => {
  window.addEventListener('message', onWindowMessage)
  void loadHtml()
})
watch(() => props.meta.id, loadHtml)
watch(
  () => [
    props.searchOptions?.query,
    props.searchOptions?.highlightAll,
    props.searchOptions?.caseSensitive,
    props.searchOptions?.matchDiacritics,
    props.searchOptions?.wholeWord,
  ],
  () => {
    postSearchToIframe()
  }
)
onBeforeUnmount(() => {
  window.removeEventListener('message', onWindowMessage)
})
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
      ref="iframeRef"
      sandbox="allow-scripts allow-forms"
      referrerpolicy="no-referrer"
      allow="camera 'none'; microphone 'none'; geolocation 'none'"
      :srcdoc="srcdoc"
      class="w-full flex-1 border-0 bg-white"
      title="Sandboxed HTML Preview"
      @load="onIframeLoad"
    />
  </div>
</template>
