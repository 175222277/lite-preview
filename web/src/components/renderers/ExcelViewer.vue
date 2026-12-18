<script setup lang="ts">
import { computed, onMounted, ref, watch } from 'vue'
import VueOfficeExcel from '@vue-office/excel'
import '@vue-office/excel/lib/index.css'
import { getRawFileUrl, type FileMeta } from '@/api/client'
import type { SearchOptions, SearchStatus } from '@/types/search'
import CsvTableViewer from './CsvTableViewer.vue'

const props = defineProps<{
  meta: FileMeta
  searchOptions?: SearchOptions
  searchActive?: boolean
}>()

const emit = defineEmits<{
  (e: 'search-status', status: SearchStatus): void
}>()

const errorMsg = ref('')
const csvRef = ref<InstanceType<typeof CsvTableViewer> | null>(null)
const fileUrl = computed(() => getRawFileUrl(props.meta.id))
const isCsv = computed(() => {
  const lower = props.meta.filename.toLowerCase()
  return lower.endsWith('.csv') || props.meta.mime === 'text/csv'
})

function onError() {
  errorMsg.value = '原生表格渲染失败，可点击右上角「切换版式 PDF 视图」使用 LibreOffice 渲染。'
}

function emitNonCsvStatus() {
  if (isCsv.value) return
  emit('search-status', {
    supported: false,
    unsupportedHint: '原生表格为 Canvas 视图，暂不支持页内文字高亮',
    canSwitchToPdf: props.meta.canConvertPdf,
    total: 0,
    currentIndex: 0,
  })
}

onMounted(emitNonCsvStatus)
watch(() => [props.meta.id, isCsv.value], emitNonCsvStatus)

defineExpose({
  searchNext: () => csvRef.value?.searchNext?.(),
  searchPrev: () => csvRef.value?.searchPrev?.(),
})
</script>

<template>
  <CsvTableViewer
    v-if="isCsv"
    ref="csvRef"
    :meta="meta"
    :search-options="searchOptions"
    :search-active="searchActive"
    @search-status="(st) => emit('search-status', st)"
  />
  <div v-else class="h-full w-full bg-white relative overflow-hidden">
    <div v-if="errorMsg" class="p-6 text-sm text-amber-700 bg-amber-50 border-b border-amber-200">
      {{ errorMsg }}
    </div>
    <VueOfficeExcel
      :src="fileUrl"
      style="height: 100%; width: 100%;"
      @error="onError"
    />
  </div>
</template>
