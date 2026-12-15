<script setup lang="ts">
import { FileQuestion, Download } from 'lucide-vue-next'
import { getRawFileUrl, type FileMeta } from '@/api/client'

defineProps<{
  meta: FileMeta
}>()
</script>

<template>
  <div class="h-full flex items-center justify-center p-6">
    <div class="max-w-md rounded-2xl bg-white border border-slate-200 p-8 text-center shadow-sm">
      <FileQuestion class="w-10 h-10 mx-auto text-slate-400" />
      <h2 class="mt-3 text-base font-semibold text-slate-900">暂不支持在线预览该格式</h2>
      <p class="mt-1.5 text-xs text-slate-500">
        文件类型：<code>{{ meta.mime }}</code>（{{ meta.filename }}）
      </p>
      <a
        :href="getRawFileUrl(meta.id, true)"
        class="mt-5 inline-flex items-center gap-1.5 rounded-lg bg-slate-900 px-4 py-2 text-xs font-medium text-white hover:bg-slate-800"
      >
        <Download class="w-4 h-4" />
        <span>下载原文件</span>
      </a>
    </div>
  </div>
</template>
