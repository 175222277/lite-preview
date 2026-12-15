<script setup lang="ts">
import { onMounted, ref, watch } from 'vue'
import { getRawFileUrl, type FileMeta } from '@/api/client'

const props = defineProps<{
  meta: FileMeta
}>()

const srcdoc = ref('')
const loading = ref(true)
const errorMsg = ref('')

async function loadSvg() {
  loading.value = true
  errorMsg.value = ''
  try {
    const res = await fetch(getRawFileUrl(props.meta.id))
    if (!res.ok) throw new Error(`加载 SVG 失败 (HTTP ${res.status})`)
    const svgText = await res.text()
    srcdoc.value = `<!doctype html><html><head><meta charset="utf-8"><meta http-equiv="Content-Security-Policy" content="default-src 'none'; style-src 'unsafe-inline'; img-src data: blob:;"><style>html,body{margin:0;height:100%;display:flex;align-items:center;justify-content:center;background:#f8fafc;}svg{max-width:100%;max-height:100%;}</style></head><body>${svgText}</body></html>`
  } catch (err: any) {
    errorMsg.value = err?.message || 'SVG 加载失败'
  } finally {
    loading.value = false
  }
}

onMounted(loadSvg)
watch(() => props.meta.id, loadSvg)
</script>

<template>
  <div class="h-full w-full flex items-center justify-center bg-slate-50">
    <div v-if="loading" class="text-sm text-slate-500">正在安全沙箱中加载 SVG...</div>
    <div v-else-if="errorMsg" class="text-sm text-red-600">{{ errorMsg }}</div>
    <iframe
      v-else
      sandbox=""
      csp="default-src 'none'; style-src 'unsafe-inline'; img-src data: blob:;"
      :srcdoc="srcdoc"
      class="w-full h-full border-0"
      title="Sandboxed SVG Preview"
    />
  </div>
</template>
