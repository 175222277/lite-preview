<script setup lang="ts">
import { onBeforeUnmount, onMounted, ref, watch } from 'vue'
import Viewer from 'viewerjs'
import 'viewerjs/dist/viewer.css'
import { getRawFileUrl, type FileMeta } from '@/api/client'

const props = defineProps<{
  meta: FileMeta
}>()

const emit = defineEmits<{
  (e: 'fallback-pdf'): void
}>()

const loading = ref(true)
const errorMsg = ref('')
const pageUrls = ref<string[]>([])
const currentPage = ref(0)
const imgRef = ref<HTMLImageElement | null>(null)
let viewer: Viewer | null = null

function revokeAll() {
  for (const u of pageUrls.value) {
    URL.revokeObjectURL(u)
  }
  pageUrls.value = []
}

function mountViewer() {
  viewer?.destroy()
  viewer = null
  if (imgRef.value && pageUrls.value[currentPage.value]) {
    viewer = new Viewer(imgRef.value, {
      inline: true,
      navbar: false,
      title: false,
    })
  }
}

async function decodeImage() {
  loading.value = true
  errorMsg.value = ''
  revokeAll()
  currentPage.value = 0

  try {
    const res = await fetch(getRawFileUrl(props.meta.id))
    if (!res.ok) throw new Error(`拉取图片失败 (HTTP ${res.status})`)

    if (props.meta.mode === 'tiff') {
      const UTIF = await import('utif2')
      const buf = await res.arrayBuffer()
      const ifds = UTIF.decode(buf)
      if (!ifds.length) throw new Error('未能解析 TIFF 图像页')
      const urls: string[] = []
      for (const ifd of ifds) {
        UTIF.decodeImage(buf, ifd)
        const rgba = UTIF.toRGBA8(ifd)
        const canvas = document.createElement('canvas')
        canvas.width = ifd.width
        canvas.height = ifd.height
        const ctx = canvas.getContext('2d')!
        const imgData = ctx.createImageData(ifd.width, ifd.height)
        imgData.data.set(rgba)
        ctx.putImageData(imgData, 0, 0)
        const blob = await new Promise<Blob>((resolve, reject) =>
          canvas.toBlob((b) => (b ? resolve(b) : reject(new Error('Canvas 导出失败'))), 'image/png')
        )
        urls.push(URL.createObjectURL(blob))
      }
      pageUrls.value = urls
    } else if (props.meta.mode === 'psd') {
      const { readPsd } = await import('ag-psd')
      const buf = await res.arrayBuffer()
      const psd = readPsd(buf)
      if (!psd.canvas) {
        throw new Error('该 PSD 未包含合成预览图（最大兼容性未开启），可降级使用 Gotenberg PDF 视图。')
      }
      const blob = await new Promise<Blob>((resolve, reject) =>
        (psd.canvas as HTMLCanvasElement).toBlob(
          (b) => (b ? resolve(b) : reject(new Error('PSD 导出失败'))),
          'image/png'
        )
      )
      pageUrls.value = [URL.createObjectURL(blob)]
    } else if (props.meta.mode === 'heic') {
      const { heicTo } = await import('heic-to/next')
      const blob = await res.blob()
      const converted = await heicTo({
        blob,
        type: 'image/jpeg',
        quality: 0.9,
      })
      const outBlob = Array.isArray(converted) ? converted[0] : converted
      pageUrls.value = [URL.createObjectURL(outBlob)]
    }

    loading.value = false
    setTimeout(mountViewer, 0)
  } catch (err: any) {
    errorMsg.value = err?.message || '特殊图片解码失败'
    loading.value = false
  }
}

watch(currentPage, () => {
  setTimeout(mountViewer, 0)
})
watch(() => props.meta.id, decodeImage)
onMounted(decodeImage)
onBeforeUnmount(() => {
  viewer?.destroy()
  revokeAll()
})
</script>

<template>
  <div class="h-full flex flex-col bg-slate-900">
    <div v-if="pageUrls.length > 1" class="h-10 shrink-0 bg-slate-800 text-slate-100 px-4 flex items-center justify-center gap-3 text-xs">
      <button
        type="button"
        class="px-2 py-1 rounded bg-slate-700 disabled:opacity-40 cursor-pointer"
        :disabled="currentPage <= 0"
        @click="currentPage--"
      >
        上一页
      </button>
      <span>TIFF 页 {{ currentPage + 1 }} / {{ pageUrls.length }}</span>
      <button
        type="button"
        class="px-2 py-1 rounded bg-slate-700 disabled:opacity-40 cursor-pointer"
        :disabled="currentPage >= pageUrls.length - 1"
        @click="currentPage++"
      >
        下一页
      </button>
    </div>

    <div class="flex-1 relative flex items-center justify-center overflow-hidden">
      <div v-if="loading" class="text-sm text-slate-300">正在浏览器端解码 {{ meta.mode.toUpperCase() }}...</div>
      <div v-else-if="errorMsg" class="max-w-md rounded-xl bg-slate-800 border border-slate-700 p-5 text-center text-xs text-slate-200">
        <p>{{ errorMsg }}</p>
        <button
          v-if="meta.mode === 'psd'"
          type="button"
          class="mt-3 rounded-lg bg-white px-3 py-1.5 font-medium text-slate-900 cursor-pointer"
          @click="emit('fallback-pdf')"
        >
          降级为服务端 PDF 渲染
        </button>
      </div>
      <img v-else-if="pageUrls[currentPage]" ref="imgRef" :src="pageUrls[currentPage]" :alt="meta.filename" class="hidden" />
    </div>
  </div>
</template>
