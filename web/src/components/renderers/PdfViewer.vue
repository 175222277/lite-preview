<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import * as pdfjsLib from 'pdfjs-dist'
import pdfWorkerUrl from 'pdfjs-dist/build/pdf.worker.min.mjs?url'
import { ZoomIn, ZoomOut, ChevronLeft, ChevronRight, Lock } from 'lucide-vue-next'
import { getPdfFileUrl, getRawFileUrl, type FileMeta } from '@/api/client'

pdfjsLib.GlobalWorkerOptions.workerSrc =
  typeof document !== 'undefined' ? new URL(pdfWorkerUrl, document.baseURI).href : pdfWorkerUrl

const props = defineProps<{
  meta: FileMeta
  singlePage?: boolean
  usePdfEndpoint?: boolean
}>()

const canvasRef = ref<HTMLCanvasElement | null>(null)
const loading = ref(true)
const errorMsg = ref('')
const needPassword = ref(false)
const passwordInput = ref('')
const currentPage = ref(1)
const totalPages = ref(0)
const scale = ref(1.25)

let pdfDoc: pdfjsLib.PDFDocumentProxy | null = null
let renderTask: pdfjsLib.RenderTask | null = null

const targetUrl = computed(() => {
  if (props.usePdfEndpoint || props.meta.mode === 'office_pdf') {
    return getPdfFileUrl(props.meta.id, {
      singlePage: props.singlePage,
      password: passwordInput.value || undefined,
    })
  }
  return getRawFileUrl(props.meta.id)
})

async function renderPage(num: number) {
  if (!pdfDoc || !canvasRef.value) return
  if (renderTask) {
    renderTask.cancel()
    renderTask = null
  }
  const page = await pdfDoc.getPage(num)
  const dpr = window.devicePixelRatio || 1
  const viewport = page.getViewport({ scale: scale.value })
  const canvas = canvasRef.value
  const ctx = canvas.getContext('2d')
  if (!ctx) return

  canvas.width = Math.floor(viewport.width * dpr)
  canvas.height = Math.floor(viewport.height * dpr)
  canvas.style.width = `${Math.floor(viewport.width)}px`
  canvas.style.height = `${Math.floor(viewport.height)}px`
  ctx.setTransform(dpr, 0, 0, dpr, 0, 0)

  renderTask = page.render({ canvasContext: ctx, viewport, canvas })
  try {
    await renderTask.promise
  } catch (err: any) {
    if (err?.name !== 'RenderingCancelledException') throw err
  }
}

async function loadPdf() {
  loading.value = true
  errorMsg.value = ''
  needPassword.value = false

  if (pdfDoc) {
    await pdfDoc.destroy()
    pdfDoc = null
  }

  try {
    // Pre-flight check for Office conversion errors (e.g. 423 PASSWORD_REQUIRED, 422 MEMORY_LIMIT_EXCEEDED)
    if (props.usePdfEndpoint || props.meta.mode === 'office_pdf') {
      const probe = await fetch(targetUrl.value, { headers: { Range: 'bytes=0-0' } })
      if (!probe.ok && probe.status !== 206) {
        const body = await probe.json().catch(() => ({}))
        if (probe.status === 423 || body.code === 'PASSWORD_REQUIRED') {
          needPassword.value = true
          loading.value = false
          return
        }
        throw new Error(body.error || `PDF 转换失败 (HTTP ${probe.status})`)
      }
    }

    const loadingTask = pdfjsLib.getDocument({
      url: targetUrl.value,
      disableAutoFetch: true,
      disableStream: false,
      password: passwordInput.value || undefined,
    })

    pdfDoc = await loadingTask.promise
    totalPages.value = pdfDoc.numPages
    currentPage.value = 1
    loading.value = false
    await nextTick()
    await renderPage(1)
  } catch (err: any) {
    if (err?.name === 'PasswordException') {
      needPassword.value = true
      loading.value = false
      return
    }
    errorMsg.value = err?.message || 'PDF 加载失败'
    loading.value = false
  }
}

function changePage(delta: number) {
  const next = currentPage.value + delta
  if (next >= 1 && next <= totalPages.value) {
    currentPage.value = next
    renderPage(next)
  }
}

function changeScale(delta: number) {
  scale.value = Math.min(3, Math.max(0.5, Number((scale.value + delta).toFixed(2))))
  renderPage(currentPage.value)
}

onMounted(loadPdf)
watch(() => [props.meta.id, props.singlePage, props.usePdfEndpoint], loadPdf)

onBeforeUnmount(async () => {
  if (renderTask) renderTask.cancel()
  if (pdfDoc) await pdfDoc.destroy()
})
</script>

<template>
  <div class="h-full flex flex-col">
    <div class="h-11 shrink-0 bg-white border-b border-slate-200 px-4 flex items-center justify-between text-xs">
      <div class="flex items-center gap-2">
        <button
          type="button"
          class="p-1.5 rounded hover:bg-slate-100 disabled:opacity-40 cursor-pointer"
          :disabled="currentPage <= 1"
          @click="changePage(-1)"
        >
          <ChevronLeft class="w-4 h-4" />
        </button>
        <span class="font-medium text-slate-700">{{ currentPage }} / {{ totalPages || '-' }}</span>
        <button
          type="button"
          class="p-1.5 rounded hover:bg-slate-100 disabled:opacity-40 cursor-pointer"
          :disabled="currentPage >= totalPages"
          @click="changePage(1)"
        >
          <ChevronRight class="w-4 h-4" />
        </button>
      </div>

      <div class="flex items-center gap-2">
        <button type="button" class="p-1.5 rounded hover:bg-slate-100 cursor-pointer" @click="changeScale(-0.2)">
          <ZoomOut class="w-4 h-4" />
        </button>
        <span class="w-12 text-center font-medium text-slate-700">{{ Math.round(scale * 100) }}%</span>
        <button type="button" class="p-1.5 rounded hover:bg-slate-100 cursor-pointer" @click="changeScale(0.2)">
          <ZoomIn class="w-4 h-4" />
        </button>
      </div>
    </div>

    <div class="flex-1 overflow-auto p-6 flex justify-center items-start">
      <div v-if="needPassword" class="mt-16 w-full max-w-sm rounded-xl bg-white border border-slate-200 p-6 shadow-sm text-center">
        <Lock class="w-8 h-8 mx-auto text-slate-500 mb-3" />
        <h2 class="text-sm font-semibold text-slate-900">此文档受密码保护</h2>
        <p class="mt-1 text-xs text-slate-500">请输入文档打开密码后继续预览</p>
        <form class="mt-4 flex gap-2" @submit.prevent="loadPdf">
          <input
            v-model="passwordInput"
            type="password"
            placeholder="输入密码"
            class="flex-1 rounded-lg border border-slate-200 px-3 py-1.5 text-sm focus:border-slate-900 focus:outline-none"
          />
          <button type="submit" class="rounded-lg bg-slate-900 px-3 py-1.5 text-xs font-medium text-white cursor-pointer">
            解锁
          </button>
        </form>
      </div>

      <div v-else-if="loading" class="mt-20 text-sm text-slate-500">
        {{ usePdfEndpoint || meta.mode === 'office_pdf' ? '正在转换并加载 PDF...' : '正在加载 PDF...' }}
      </div>

      <div v-else-if="errorMsg" class="mt-20 max-w-md rounded-xl bg-red-50 border border-red-200 p-4 text-xs text-red-700">
        {{ errorMsg }}
      </div>

      <canvas v-else ref="canvasRef" class="bg-white shadow-md rounded" />
    </div>
  </div>
</template>
