<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import PostalMime from 'postal-mime'
import MsgReader from '@kenjiuno/msgreader'
import { Paperclip } from 'lucide-vue-next'
import { getRawFileUrl, type FileMeta } from '@/api/client'
import { useDomSearch } from '@/composables/useDomSearch'
import type { SearchOptions, SearchStatus } from '@/types/search'
import { findTextMatches } from '@/utils/textSearch'

interface ParsedAttachment {
  filename: string
  mimeType: string
  url: string
}

interface ParsedEmail {
  subject: string
  from: string
  to: string
  date: string
  rawHtml: string
  text: string
  attachments: ParsedAttachment[]
}

const props = defineProps<{
  meta: FileMeta
  searchOptions?: SearchOptions
  searchActive?: boolean
}>()

const emit = defineEmits<{
  (e: 'search-status', status: SearchStatus): void
}>()

const loading = ref(true)
const errorMsg = ref('')
const email = ref<ParsedEmail | null>(null)
const preRef = ref<HTMLElement | null>(null)
const htmlIframeSrc = ref('')
const htmlTotal = ref(0)
const htmlActiveIdx = ref(-1)
let activeHtmlBlobUrl = ''

const plainTextReady = computed(() => !loading.value && !errorMsg.value && Boolean(email.value && !email.value.rawHtml))
const { runSearch: runPlainSearch, clearSearch: clearPlainSearch, searchNext: plainNext, searchPrev: plainPrev } = useDomSearch({
  containerRef: preRef,
  scrollHostRef: preRef,
  ready: plainTextReady,
  getSearchOptions: () => props.searchOptions,
  emitStatus: (st) => {
    if (email.value && !email.value.rawHtml) emit('search-status', st)
  },
})

function revokeHtmlBlob() {
  if (activeHtmlBlobUrl) {
    URL.revokeObjectURL(activeHtmlBlobUrl)
    activeHtmlBlobUrl = ''
  }
}

function wrapSandboxedHtml(rawHtml: string, highlightAll: boolean): string {
  const hlBg = highlightAll ? '#fde047' : 'transparent'
  const hlColor = highlightAll ? '#0f172a' : 'inherit'
  return `<!doctype html><html><head><meta charset="utf-8"><meta http-equiv="Content-Security-Policy" content="default-src 'none'; style-src 'unsafe-inline'; img-src data: blob:;"><style>body{font-family:system-ui,-apple-system,sans-serif;padding:20px;margin:0;color:#1e293b;line-height:1.6;}img{max-width:100%;height:auto;}mark.lp-hl-mark{background-color:${hlBg};color:${hlColor};border-radius:2px;padding:0;}mark.lp-hl-mark:target{background-color:#ea580c;color:#ffffff;}</style></head><body>${rawHtml}</body></html>`
}

function highlightEmailHtml(rawHtml: string, opts?: SearchOptions): { html: string; total: number } {
  if (!opts?.query || typeof DOMParser === 'undefined') {
    return { html: rawHtml, total: 0 }
  }
  const doc = new DOMParser().parseFromString(rawHtml, 'text/html')
  if (!doc.body) return { html: rawHtml, total: 0 }

  const walker = doc.createTreeWalker(doc.body, NodeFilter.SHOW_TEXT)
  const textNodes: Text[] = []
  for (let n = walker.nextNode(); n; n = walker.nextNode()) {
    const parentTag = n.parentElement?.tagName
    if (parentTag === 'SCRIPT' || parentTag === 'STYLE') continue
    if (n.nodeValue) textNodes.push(n as Text)
  }

  let matchCounter = 0
  for (const node of textNodes) {
    const raw = node.nodeValue || ''
    const matches = findTextMatches(raw, opts)
    if (matches.length === 0) continue

    const frag = doc.createDocumentFragment()
    let cursor = 0
    for (const m of matches) {
      if (m.start > cursor) {
        frag.append(raw.slice(cursor, m.start))
      }
      const mark = doc.createElement('mark')
      mark.className = 'lp-hl-mark'
      mark.id = `lp-hl-${matchCounter}`
      mark.textContent = raw.slice(m.start, m.end)
      frag.append(mark)
      matchCounter++
      cursor = m.end
    }
    if (cursor < raw.length) {
      frag.append(raw.slice(cursor))
    }
    node.replaceWith(frag)
  }

  return { html: doc.body.innerHTML, total: matchCounter }
}

function rebuildHtmlBlob(jumpToFirst: boolean) {
  if (!email.value?.rawHtml) return
  revokeHtmlBlob()
  const opts = props.searchOptions
  const { html: bodyHtml, total } = highlightEmailHtml(email.value.rawHtml, opts)
  const fullHtml = wrapSandboxedHtml(bodyHtml, opts?.highlightAll ?? true)
  activeHtmlBlobUrl = URL.createObjectURL(new Blob([fullHtml], { type: 'text/html;charset=utf-8' }))

  htmlTotal.value = total
  if (total === 0) {
    htmlActiveIdx.value = -1
    htmlIframeSrc.value = activeHtmlBlobUrl
  } else {
    if (jumpToFirst || htmlActiveIdx.value < 0 || htmlActiveIdx.value >= total) {
      htmlActiveIdx.value = 0
    }
    htmlIframeSrc.value = `${activeHtmlBlobUrl}#lp-hl-${htmlActiveIdx.value}`
  }

  emit('search-status', {
    supported: true,
    total,
    currentIndex: total > 0 && htmlActiveIdx.value >= 0 ? htmlActiveIdx.value + 1 : 0,
  })
}

function searchNext() {
  if (email.value?.rawHtml) {
    if (htmlTotal.value === 0 || !activeHtmlBlobUrl) return
    htmlActiveIdx.value = (htmlActiveIdx.value + 1) % htmlTotal.value
    htmlIframeSrc.value = `${activeHtmlBlobUrl}#lp-hl-${htmlActiveIdx.value}`
    emit('search-status', {
      supported: true,
      total: htmlTotal.value,
      currentIndex: htmlActiveIdx.value + 1,
    })
    return
  }
  plainNext()
}

function searchPrev() {
  if (email.value?.rawHtml) {
    if (htmlTotal.value === 0 || !activeHtmlBlobUrl) return
    htmlActiveIdx.value = (htmlActiveIdx.value - 1 + htmlTotal.value) % htmlTotal.value
    htmlIframeSrc.value = `${activeHtmlBlobUrl}#lp-hl-${htmlActiveIdx.value}`
    emit('search-status', {
      supported: true,
      total: htmlTotal.value,
      currentIndex: htmlActiveIdx.value + 1,
    })
    return
  }
  plainPrev()
}

defineExpose({
  searchNext,
  searchPrev,
})

async function parseEmail() {
  clearPlainSearch()
  revokeHtmlBlob()
  htmlIframeSrc.value = ''
  htmlTotal.value = 0
  htmlActiveIdx.value = -1
  loading.value = true
  errorMsg.value = ''
  if (email.value) {
    for (const a of email.value.attachments) URL.revokeObjectURL(a.url)
  }
  email.value = null

  try {
    const res = await fetch(getRawFileUrl(props.meta.id))
    if (!res.ok) throw new Error(`拉取邮件失败 (HTTP ${res.status})`)
    const buf = await res.arrayBuffer()
    const isMsg = props.meta.filename.toLowerCase().endsWith('.msg')

    if (isMsg) {
      const reader = new MsgReader(buf)
      const data: any = reader.getFileData()
      const atts: ParsedAttachment[] = (data.attachments || []).map((att: any) => {
        const content = reader.getAttachment(att)
        const blob = new Blob([new Uint8Array(content.content)], { type: 'application/octet-stream' })
        return {
          filename: att.fileName || att.name || 'attachment',
          mimeType: 'application/octet-stream',
          url: URL.createObjectURL(blob),
        }
      })
      const rawHtml = data.bodyHTML || ''
      email.value = {
        subject: data.subject || '(无主题)',
        from: data.senderName ? `${data.senderName} <${data.senderEmail || ''}>` : (data.senderEmail || '-'),
        to: (data.recipients || []).map((r: any) => r.name || r.email).join(', ') || '-',
        date: data.messageDeliveryTime || data.creationTime || '-',
        rawHtml,
        text: data.body || '',
        attachments: atts,
      }
    } else {
      // Security limits on postal-mime against deeply nested / oversized header DoS
      const parser = new PostalMime({
        maxNestingDepth: 20,
        maxHeadersSize: 1024 * 1024,
      })
      const parsed = await parser.parse(buf)
      const atts: ParsedAttachment[] = (parsed.attachments || []).map((att) => {
        const bytes = typeof att.content === 'string' ? new TextEncoder().encode(att.content) : new Uint8Array(att.content as ArrayBuffer)
        const blob = new Blob([bytes], { type: att.mimeType || 'application/octet-stream' })
        return {
          filename: att.filename || 'attachment',
          mimeType: att.mimeType || 'application/octet-stream',
          url: URL.createObjectURL(blob),
        }
      })
      const fmtAddr = (a?: { name?: string; address?: string }) =>
        a ? (a.name ? `${a.name} <${a.address || ''}>` : (a.address || '')) : '-'
      email.value = {
        subject: parsed.subject || '(无主题)',
        from: fmtAddr(parsed.from),
        to: (parsed.to || []).map(fmtAddr).join(', ') || '-',
        date: parsed.date || '-',
        rawHtml: parsed.html || '',
        text: parsed.text || '',
        attachments: atts,
      }
    }
  } catch (err: any) {
    errorMsg.value = err?.message || '邮件解析失败'
  } finally {
    loading.value = false
    await nextTick()
    if (email.value?.rawHtml) {
      rebuildHtmlBlob(true)
    } else if (email.value) {
      runPlainSearch(true)
    }
  }
}

onMounted(parseEmail)
watch(() => props.meta.id, parseEmail)
watch(
  () => [
    props.searchOptions?.query,
    props.searchOptions?.highlightAll,
    props.searchOptions?.caseSensitive,
    props.searchOptions?.matchDiacritics,
    props.searchOptions?.wholeWord,
  ],
  (
    [q, , cs, md, ww],
    [pq, , pcs, pmd, pww]
  ) => {
    if (email.value?.rawHtml) {
      const queryChanged = q !== pq || cs !== pcs || md !== pmd || ww !== pww
      rebuildHtmlBlob(queryChanged)
    }
  }
)
onBeforeUnmount(() => {
  revokeHtmlBlob()
  if (email.value) {
    for (const a of email.value.attachments) URL.revokeObjectURL(a.url)
  }
})
</script>

<template>
  <div class="h-full flex flex-col bg-white overflow-hidden">
    <div v-if="loading" class="flex-1 flex items-center justify-center text-sm text-slate-500">正在解析邮件...</div>
    <div v-else-if="errorMsg" class="flex-1 flex items-center justify-center text-sm text-red-600">{{ errorMsg }}</div>
    <template v-else-if="email">
      <div class="shrink-0 border-b border-slate-200 bg-slate-50 px-6 py-4 space-y-1.5 text-xs">
        <h2 class="text-base font-semibold text-slate-900">{{ email.subject }}</h2>
        <div class="text-slate-600"><span class="font-medium text-slate-800">发件人：</span>{{ email.from }}</div>
        <div class="text-slate-600"><span class="font-medium text-slate-800">收件人：</span>{{ email.to }}</div>
        <div class="text-slate-500"><span class="font-medium text-slate-700">日期：</span>{{ email.date }}</div>
        <div v-if="email.attachments.length" class="pt-2 flex flex-wrap gap-2">
          <a
            v-for="att in email.attachments"
            :key="att.url"
            :href="att.url"
            :download="att.filename"
            class="inline-flex items-center gap-1 rounded-md border border-slate-200 bg-white px-2.5 py-1 text-xs text-slate-700 hover:bg-slate-100"
          >
            <Paperclip class="w-3.5 h-3.5 text-slate-400" />
            <span>{{ att.filename }}</span>
          </a>
        </div>
      </div>

      <div class="flex-1 min-h-0">
        <iframe
          v-if="email.rawHtml"
          sandbox=""
          csp="default-src 'none'; style-src 'unsafe-inline'; img-src data: blob:;"
          :src="htmlIframeSrc"
          class="w-full h-full border-0"
          title="Sandboxed Email Body"
        />
        <pre v-else ref="preRef" class="h-full overflow-auto p-6 text-sm text-slate-800 whitespace-pre-wrap font-sans">{{ email.text }}</pre>
      </div>
    </template>
  </div>
</template>
