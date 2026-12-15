<script setup lang="ts">
import { onMounted, ref, watch } from 'vue'
import MarkdownIt from 'markdown-it'
import DOMPurify from 'dompurify'
import { getRawFileUrl, type FileMeta } from '@/api/client'

const props = defineProps<{
  meta: FileMeta
}>()

const md = new MarkdownIt({ html: false, linkify: true, typographer: true })
const loading = ref(true)
const errorMsg = ref('')
const html = ref('')

async function loadMarkdown() {
  loading.value = true
  errorMsg.value = ''
  try {
    const res = await fetch(getRawFileUrl(props.meta.id))
    if (!res.ok) throw new Error(`加载 Markdown 失败 (HTTP ${res.status})`)
    const text = await res.text()
    html.value = DOMPurify.sanitize(md.render(text))
  } catch (err: any) {
    errorMsg.value = err?.message || 'Markdown 渲染失败'
  } finally {
    loading.value = false
  }
}

onMounted(loadMarkdown)
watch(() => props.meta.id, loadMarkdown)
</script>

<template>
  <div class="h-full overflow-auto bg-white">
    <div v-if="loading" class="p-8 text-center text-sm text-slate-500">正在渲染 Markdown...</div>
    <div v-else-if="errorMsg" class="p-8 text-center text-sm text-red-600">{{ errorMsg }}</div>
    <article v-else class="markdown-body max-w-4xl mx-auto px-6 py-8 text-slate-800" v-html="html" />
  </div>
</template>
