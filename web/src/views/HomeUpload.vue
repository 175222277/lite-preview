<script setup lang="ts">
import { onMounted, ref } from 'vue'
import { useRouter } from 'vue-router'
import { UploadCloud, FileText, ShieldCheck, Layers } from 'lucide-vue-next'
import ApiDocsSection from '@/components/ApiDocsSection.vue'
import { fetchPublicConfig, formatBytes, uploadFile, type PublicConfig, type UploadProgress } from '@/api/client'

const router = useRouter()
const config = ref<PublicConfig>({ enableUploadUi: true, maxUploadSizeMb: 300, enableDwgPlugin: false })
const dragging = ref(false)
const uploading = ref(false)
const uploadProgress = ref<UploadProgress | null>(null)
const errorMsg = ref('')
const watermark = ref('')
const apiKey = ref('')
const fileInput = ref<HTMLInputElement | null>(null)

onMounted(async () => {
  config.value = await fetchPublicConfig()
})

async function handleFiles(files: FileList | null) {
  if (!files || files.length === 0) return
  const file = files[0]
  errorMsg.value = ''

  const maxBytes = config.value.maxUploadSizeMb * 1024 * 1024
  if (maxBytes > 0 && file.size > maxBytes) {
    errorMsg.value = `文件「${file.name}」大小 (${formatBytes(file.size)}) 超过当前上传上限 ${config.value.maxUploadSizeMb} MB`
    if (fileInput.value) fileInput.value.value = ''
    return
  }

  uploading.value = true
  uploadProgress.value = { percent: 0, loaded: 0, total: file.size }
  try {
    const meta = await uploadFile(file, {
      watermark: watermark.value.trim() || undefined,
      apiKey: apiKey.value.trim() || undefined,
      onProgress: (p) => {
        uploadProgress.value = p
      },
    })
    const targetUrl = router.resolve(`/view/${meta.id}`).href
    const opened = window.open(targetUrl, '_blank', 'noopener,noreferrer')
    if (!opened) {
      await router.push(`/view/${meta.id}`)
    }
  } catch (err: any) {
    errorMsg.value = err?.message || '上传失败'
  } finally {
    uploading.value = false
    uploadProgress.value = null
    if (fileInput.value) fileInput.value.value = ''
  }
}

function onDrop(e: DragEvent) {
  dragging.value = false
  handleFiles(e.dataTransfer?.files || null)
}
</script>

<template>
  <div class="min-h-screen bg-slate-50 flex flex-col items-center px-4 py-12">
    <div class="w-full max-w-3xl space-y-6">
      <div class="text-center mb-8">
        <div class="inline-flex items-center gap-2 rounded-full bg-slate-900 px-3 py-1 text-xs font-medium text-white mb-3">
          <span>LitePreview v1</span>
        </div>
        <h1 class="text-3xl font-bold tracking-tight text-slate-900">轻量级在线文件预览服务</h1>
        <p class="mt-2 text-sm text-slate-600">
          单镜像零外部依赖 · 前端懒加载直出 · Office 按需转换自动休眠
        </p>
      </div>

      <div v-if="!config.enableUploadUi" class="rounded-2xl border border-slate-200 bg-white p-8 text-center shadow-sm">
        <p class="text-sm text-slate-600">当前实例已关闭交互式上传页面，请通过 <code>/api/v1/upload</code> 或 <code>/onlinePreview</code> 访问。</p>
      </div>

      <div v-else class="rounded-2xl border border-slate-200 bg-white p-6 shadow-sm space-y-5">
        <div
          class="relative rounded-xl border-2 border-dashed p-10 text-center transition-colors cursor-pointer"
          :class="dragging ? 'border-slate-900 bg-slate-50' : 'border-slate-300 hover:border-slate-400'"
          @dragover.prevent="dragging = true"
          @dragleave.prevent="dragging = false"
          @drop.prevent="onDrop"
          @click="fileInput?.click()"
        >
          <input
            ref="fileInput"
            type="file"
            class="hidden"
            @change="(e) => handleFiles((e.target as HTMLInputElement).files)"
          />
          <UploadCloud class="mx-auto h-10 w-10 text-slate-400" />
          <p class="mt-3 text-sm font-medium text-slate-800">
            <template v-if="uploading && uploadProgress">
              {{ uploadProgress.percent >= 100 ? '上传完成，正在识别文件类型...' : `正在上传 ${uploadProgress.percent}% · ${formatBytes(uploadProgress.loaded)} / ${formatBytes(uploadProgress.total)}` }}
            </template>
            <template v-else-if="uploading">
              正在上传并识别文件类型...
            </template>
            <template v-else>
              拖拽文件到此处，或点击选择文件
            </template>
          </p>
          <div v-if="uploading && uploadProgress" class="mt-3 mx-auto max-w-xs h-1.5 bg-slate-200 rounded-full overflow-hidden">
            <div
              class="h-full bg-slate-900 transition-all duration-150"
              :style="{ width: `${uploadProgress.percent}%` }"
            />
          </div>
          <p class="mt-1 text-xs text-slate-500">
            单文件上限 {{ config.maxUploadSizeMb }} MB · 支持 Office / PDF / 表格 / 图片 / 音视频 / 代码 / 压缩包 / OFD / 邮件 / EPUB / 3D / DXF / XMind / BPMN
          </p>
        </div>

        <div class="grid grid-cols-1 sm:grid-cols-2 gap-3">
          <div>
            <label class="block text-xs font-medium text-slate-600 mb-1">可选水印文本</label>
            <input
              v-model="watermark"
              type="text"
              placeholder="例如：内部资料 严禁外传"
              class="w-full rounded-lg border border-slate-200 px-3 py-2 text-sm focus:border-slate-900 focus:outline-none"
            />
          </div>
          <div>
            <label class="block text-xs font-medium text-slate-600 mb-1">可选 API Key（若服务端启用）</label>
            <input
              v-model="apiKey"
              type="password"
              placeholder="X-API-Key"
              class="w-full rounded-lg border border-slate-200 px-3 py-2 text-sm focus:border-slate-900 focus:outline-none"
            />
          </div>
        </div>

        <div v-if="errorMsg" class="rounded-lg bg-red-50 border border-red-200 px-3 py-2 text-xs text-red-700">
          {{ errorMsg }}
        </div>

        <div class="grid grid-cols-3 gap-3 pt-2 border-t border-slate-100 text-xs text-slate-500">
          <div class="flex items-center gap-1.5">
            <FileText class="w-4 h-4 text-slate-400 shrink-0" />
            <span>Range 流式直出</span>
          </div>
          <div class="flex items-center gap-1.5">
            <Layers class="w-4 h-4 text-slate-400 shrink-0" />
            <span>压缩包零落盘浏览</span>
          </div>
          <div class="flex items-center gap-1.5">
            <ShieldCheck class="w-4 h-4 text-slate-400 shrink-0" />
            <span>沙箱隔离 + 防篡改水印</span>
          </div>
        </div>
      </div>

      <ApiDocsSection :max-upload-size-mb="config.maxUploadSizeMb" />
    </div>
  </div>
</template>
