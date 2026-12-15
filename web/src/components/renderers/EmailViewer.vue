<script setup lang="ts">
import { onMounted, ref, watch } from 'vue'
import PostalMime from 'postal-mime'
import MsgReader from '@kenjiuno/msgreader'
import { Paperclip } from 'lucide-vue-next'
import { getRawFileUrl, type FileMeta } from '@/api/client'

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
  htmlSrcdoc: string
  text: string
  attachments: ParsedAttachment[]
}

const props = defineProps<{
  meta: FileMeta
}>()

const loading = ref(true)
const errorMsg = ref('')
const email = ref<ParsedEmail | null>(null)

function wrapSandboxedHtml(rawHtml: string): string {
  return `<!doctype html><html><head><meta charset="utf-8"><meta http-equiv="Content-Security-Policy" content="default-src 'none'; style-src 'unsafe-inline'; img-src data: blob:;"><style>body{font-family:system-ui,-apple-system,sans-serif;padding:20px;margin:0;color:#1e293b;line-height:1.6;}img{max-width:100%;height:auto;}</style></head><body>${rawHtml}</body></html>`
}

async function parseEmail() {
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
        htmlSrcdoc: rawHtml ? wrapSandboxedHtml(rawHtml) : '',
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
        htmlSrcdoc: parsed.html ? wrapSandboxedHtml(parsed.html) : '',
        text: parsed.text || '',
        attachments: atts,
      }
    }
  } catch (err: any) {
    errorMsg.value = err?.message || '邮件解析失败'
  } finally {
    loading.value = false
  }
}

onMounted(parseEmail)
watch(() => props.meta.id, parseEmail)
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
          v-if="email.htmlSrcdoc"
          sandbox=""
          csp="default-src 'none'; style-src 'unsafe-inline'; img-src data: blob:;"
          :srcdoc="email.htmlSrcdoc"
          class="w-full h-full border-0"
          title="Sandboxed Email Body"
        />
        <pre v-else class="h-full overflow-auto p-6 text-sm text-slate-800 whitespace-pre-wrap font-sans">{{ email.text }}</pre>
      </div>
    </template>
  </div>
</template>
