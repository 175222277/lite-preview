<script setup lang="ts">
import { computed, ref } from 'vue'
import VueOfficeExcel from '@vue-office/excel'
import '@vue-office/excel/lib/index.css'
import { getRawFileUrl, type FileMeta } from '@/api/client'
import CsvTableViewer from './CsvTableViewer.vue'

const props = defineProps<{
  meta: FileMeta
}>()

const errorMsg = ref('')
const fileUrl = computed(() => getRawFileUrl(props.meta.id))
const isCsv = computed(() => {
  const lower = props.meta.filename.toLowerCase()
  return lower.endsWith('.csv') || props.meta.mime === 'text/csv'
})

function onError() {
  errorMsg.value = '原生表格渲染失败，可点击右上角「切换版式 PDF 视图」使用 LibreOffice 渲染。'
}
</script>

<template>
  <CsvTableViewer v-if="isCsv" :meta="meta" />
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
