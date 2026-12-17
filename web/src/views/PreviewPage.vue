<script setup lang="ts">
import { computed, onMounted, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { fetchFileMeta, type FileMeta } from '@/api/client'
import { resolveRenderer } from '@/registry/renderers'
import TopToolbar from '@/components/TopToolbar.vue'
import WatermarkLayer from '@/components/WatermarkLayer.vue'

const props = defineProps<{
  id?: string
  embedded?: boolean
}>()

const route = useRoute()
const router = useRouter()

const effectiveId = computed(() => props.id || String(route.params.id || ''))
const meta = ref<FileMeta | null>(null)
const loading = ref(true)
const errorMsg = ref('')
const excelAsPdf = ref(false)
const docxAsPdf = ref(false)
const htmlAsCode = ref(false)
const forcePdfFallback = ref(false)

const useSinglePageExcelPdf = computed(() => {
  if (!meta.value || meta.value.mode !== 'excel' || !excelAsPdf.value) return false
  const isCsv = meta.value.filename.toLowerCase().endsWith('.csv') || meta.value.mime === 'text/csv'
  // Avoid LibreOffice singlePage=true hang/OOM on large spreadsheets or multi-thousand-row CSVs
  return isCsv ? meta.value.size <= 100 * 1024 : meta.value.size <= 512 * 1024
})

const activeRenderer = computed(() => {
  if (!meta.value) return null
  if (meta.value.mode === 'excel' && excelAsPdf.value) {
    return resolveRenderer('office_pdf')
  }
  if (meta.value.mode === 'docx' && (docxAsPdf.value || forcePdfFallback.value)) {
    return resolveRenderer('office_pdf')
  }
  if (meta.value.mode === 'psd' && forcePdfFallback.value) {
    return resolveRenderer('office_pdf')
  }
  if (meta.value.mode === 'html' && htmlAsCode.value) {
    return resolveRenderer('code')
  }
  return resolveRenderer(meta.value.mode)
})

async function loadMeta() {
  if (!effectiveId.value) return
  loading.value = true
  errorMsg.value = ''
  excelAsPdf.value = false
  docxAsPdf.value = false
  htmlAsCode.value = false
  forcePdfFallback.value = false
  try {
    meta.value = await fetchFileMeta(effectiveId.value)
  } catch (err: any) {
    errorMsg.value = err?.message || '无法加载文件元数据'
    meta.value = null
  } finally {
    loading.value = false
  }
}

onMounted(loadMeta)
watch(effectiveId, loadMeta)
</script>

<template>
  <div class="h-full min-h-0 flex flex-col bg-slate-100 relative overflow-hidden">
    <TopToolbar
      v-if="meta && !embedded"
      :meta="meta"
      :excel-as-pdf="excelAsPdf"
      :docx-as-pdf="docxAsPdf || forcePdfFallback"
      :html-as-code="htmlAsCode"
      :show-back="false"
      @toggle-excel-pdf="excelAsPdf = !excelAsPdf"
      @toggle-docx-pdf="docxAsPdf = !(docxAsPdf || forcePdfFallback); forcePdfFallback = false"
      @toggle-html-code="htmlAsCode = !htmlAsCode"
    />

    <main class="flex-1 min-h-0 relative overflow-hidden">
      <div v-if="loading" class="h-full flex items-center justify-center text-sm text-slate-500">
        正在加载预览会话...
      </div>

      <div v-else-if="errorMsg || !meta" class="h-full flex flex-col items-center justify-center p-6 text-center">
        <p class="text-sm font-medium text-red-600">{{ errorMsg || '文件不存在或已过期' }}</p>
        <button
          v-if="!embedded"
          type="button"
          class="mt-4 rounded-lg bg-slate-900 px-4 py-2 text-xs font-medium text-white cursor-pointer"
          @click="router.push('/')"
        >
          返回上传页
        </button>
      </div>

      <Suspense v-else>
        <component
          :is="activeRenderer"
          :meta="meta"
          :single-page="useSinglePageExcelPdf"
          :use-pdf-endpoint="meta.mode === 'office_pdf' || (meta.mode === 'excel' && excelAsPdf) || (meta.mode === 'docx' && (docxAsPdf || forcePdfFallback)) || (meta.mode === 'psd' && forcePdfFallback)"
          @fallback-pdf="forcePdfFallback = true"
          @fallback-code="htmlAsCode = true"
        />
        <template #fallback>
          <div class="h-full flex items-center justify-center text-sm text-slate-500">
            正在按需加载渲染引擎...
          </div>
        </template>
      </Suspense>
    </main>

    <WatermarkLayer v-if="meta?.watermark && !embedded" :text="meta.watermark" />
  </div>
</template>
