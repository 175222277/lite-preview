<script setup lang="ts">
import { ArrowLeft, Code, Download, FileText, FileSpreadsheet, Globe, Search } from 'lucide-vue-next'
import { formatBytes, getRawFileUrl, type FileMeta } from '@/api/client'

defineProps<{
  meta: FileMeta
  excelAsPdf?: boolean
  docxAsPdf?: boolean
  htmlAsCode?: boolean
  showBack?: boolean
  searchOpen?: boolean
  searchCount?: number
  searchIndex?: number
}>()

const emit = defineEmits<{
  (e: 'back'): void
  (e: 'toggle-excel-pdf'): void
  (e: 'toggle-docx-pdf'): void
  (e: 'toggle-html-code'): void
  (e: 'toggle-search'): void
}>()
</script>

<template>
  <header class="h-14 shrink-0 border-b border-slate-200 bg-white px-4 flex items-center justify-between gap-4 z-20">
    <div class="flex items-center gap-3 min-w-0">
      <button
        v-if="showBack"
        type="button"
        class="inline-flex items-center gap-1.5 rounded-lg border border-slate-200 px-2.5 py-1.5 text-sm text-slate-600 hover:bg-slate-50 cursor-pointer"
        @click="emit('back')"
      >
        <ArrowLeft class="w-4 h-4" />
        <span>返回</span>
      </button>
      <div class="min-w-0">
        <h1 class="truncate text-sm font-semibold text-slate-900" :title="meta.filename">
          {{ meta.filename }}
        </h1>
        <div class="flex items-center gap-2 text-xs text-slate-500">
          <span>{{ formatBytes(meta.size) }}</span>
          <span>·</span>
          <span class="uppercase">{{ meta.mode }}</span>
          <span class="hidden sm:inline">· {{ meta.mime }}</span>
        </div>
      </div>
    </div>

    <div class="flex items-center gap-2 shrink-0">
      <button
        v-if="meta.mode === 'excel' && meta.canConvertPdf"
        type="button"
        class="inline-flex items-center gap-1.5 rounded-lg border border-slate-200 bg-slate-50 px-3 py-1.5 text-xs font-medium text-slate-700 hover:bg-slate-100 cursor-pointer"
        @click="emit('toggle-excel-pdf')"
      >
        <component :is="excelAsPdf ? FileSpreadsheet : FileText" class="w-4 h-4" />
        <span>{{ excelAsPdf ? '切换原生表格视图' : '切换版式 PDF 视图' }}</span>
      </button>

      <button
        v-if="meta.mode === 'docx' && meta.canConvertPdf"
        type="button"
        class="inline-flex items-center gap-1.5 rounded-lg border border-slate-200 bg-slate-50 px-3 py-1.5 text-xs font-medium text-slate-700 hover:bg-slate-100 cursor-pointer"
        @click="emit('toggle-docx-pdf')"
      >
        <FileText class="w-4 h-4" />
        <span>{{ docxAsPdf ? '切换极速原生视图' : '切换版式 PDF 视图' }}</span>
      </button>

      <button
        v-if="meta.mode === 'html'"
        type="button"
        class="inline-flex items-center gap-1.5 rounded-lg border border-slate-200 bg-slate-50 px-3 py-1.5 text-xs font-medium text-slate-700 hover:bg-slate-100 cursor-pointer"
        @click="emit('toggle-html-code')"
      >
        <component :is="htmlAsCode ? Globe : Code" class="w-4 h-4" />
        <span>{{ htmlAsCode ? '切换网页预览' : '切换源码视图' }}</span>
      </button>

      <button
        type="button"
        class="inline-flex items-center gap-1.5 rounded-lg border px-3 py-1.5 text-xs font-medium transition-colors cursor-pointer"
        :class="searchOpen ? 'border-slate-900 bg-slate-900 text-white' : 'border-slate-200 bg-slate-50 text-slate-700 hover:bg-slate-100'"
        :aria-pressed="searchOpen"
        title="全文检索与高亮 (Ctrl+F)"
        @click="emit('toggle-search')"
      >
        <Search class="w-4 h-4" />
        <span class="hidden sm:inline">检索</span>
        <span
          v-if="searchCount && searchCount > 0"
          class="rounded px-1.5 py-0.5 text-[10px] tabular-nums leading-none"
          :class="searchOpen ? 'bg-white/20 text-white' : 'bg-amber-100 text-amber-800'"
        >
          {{ searchIndex }}/{{ searchCount }}
        </span>
      </button>

      <a
        :href="getRawFileUrl(meta.id, true)"
        class="inline-flex items-center gap-1.5 rounded-lg bg-slate-900 px-3 py-1.5 text-xs font-medium text-white hover:bg-slate-800"
      >
        <Download class="w-4 h-4" />
        <span>下载原文件</span>
      </a>
    </div>
  </header>
</template>
