<script setup lang="ts">
import { onMounted, ref } from 'vue'
import { useRouter } from 'vue-router'
import { UploadCloud, FileText, BookOpen } from 'lucide-vue-next'
import ApiDocsSection from '@/components/ApiDocsSection.vue'
import SupportedFormatsSection from '@/components/SupportedFormatsSection.vue'
import { fetchPublicConfig, formatBytes, uploadFile, type PublicConfig, type UploadProgress } from '@/api/client'

type NavTab = 'preview' | 'docs'

const router = useRouter()
const activeTab = ref<NavTab>('preview')
const config = ref<PublicConfig>({ enableUploadUi: true, maxUploadSizeMb: 1024, enableDwgPlugin: false })
const dragging = ref(false)
const uploading = ref(false)
const uploadProgress = ref<UploadProgress | null>(null)
const errorMsg = ref('')
const watermark = ref('')
const highlight = ref('')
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
  uploadProgress.value = { phase: 'hashing', percent: 0, loaded: 0, total: file.size }
  try {
    const hl = highlight.value.trim() || undefined
    const meta = await uploadFile(file, {
      watermark: watermark.value.trim() || undefined,
      highlight: hl,
      apiKey: apiKey.value.trim() || undefined,
      onProgress: (p) => {
        uploadProgress.value = p
      },
    })
    const routeTarget = {
      path: `/view/${meta.id}`,
      query: hl ? { highlight: hl } : undefined,
    }
    const targetUrl = router.resolve(routeTarget).href
    // Passing 'noopener' in windowFeatures makes window.open return null per HTML spec,
    // which previously triggered the fallback router.push on the homepage.
    const opened = window.open(targetUrl, '_blank')
    if (opened) {
      opened.opener = null
    } else {
      await router.push(routeTarget)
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
  <div class="min-h-screen bg-slate-50 text-slate-900 flex flex-col">
    <!-- Top Navigation -->
    <header class="sticky top-0 z-20 border-b border-slate-200 bg-white/95 backdrop-blur">
      <div class="mx-auto flex h-14 w-full max-w-4xl items-center justify-between gap-4 px-4">
        <div class="flex items-center gap-6">
          <button
            type="button"
            class="flex items-center gap-2 text-sm font-semibold tracking-tight text-slate-900 cursor-pointer"
            @click="activeTab = 'preview'"
          >
            <span class="flex h-7 w-7 items-center justify-center rounded-lg bg-slate-900 text-xs font-bold text-white">
              LP
            </span>
            <span>LitePreview</span>
          </button>

          <nav class="flex items-center gap-1 rounded-lg bg-slate-100 p-1" aria-label="主导航">
            <button
              type="button"
              class="inline-flex items-center gap-1.5 rounded-md px-3 py-1.5 text-xs font-medium transition-colors cursor-pointer"
              :class="
                activeTab === 'preview'
                  ? 'bg-white text-slate-900 shadow-xs'
                  : 'text-slate-600 hover:text-slate-900'
              "
              @click="activeTab = 'preview'"
            >
              <FileText class="h-3.5 w-3.5" />
              <span>文件预览</span>
            </button>
            <button
              type="button"
              class="inline-flex items-center gap-1.5 rounded-md px-3 py-1.5 text-xs font-medium transition-colors cursor-pointer"
              :class="
                activeTab === 'docs'
                  ? 'bg-white text-slate-900 shadow-xs'
                  : 'text-slate-600 hover:text-slate-900'
              "
              @click="activeTab = 'docs'"
            >
              <BookOpen class="h-3.5 w-3.5" />
              <span>API 文档</span>
            </button>
          </nav>
        </div>

        <span class="hidden sm:inline-block text-xs text-slate-500">
          单文件上限 {{ config.maxUploadSizeMb }} MB
        </span>
      </div>
    </header>

    <!-- Main Content -->
    <main class="mx-auto w-full max-w-4xl flex-1 px-4 py-6">
      <!-- Tab 1: Upload + Supported Formats -->
      <div v-show="activeTab === 'preview'" class="space-y-5">
        <div v-if="!config.enableUploadUi" class="rounded-xl border border-slate-200 bg-white p-8 text-center shadow-xs">
          <p class="text-sm text-slate-600">
            当前实例已关闭交互式上传页面，请切换到上方「API 文档」查看接口调用方式。
          </p>
        </div>

        <div v-else class="rounded-xl border border-slate-200 bg-white p-5 shadow-xs space-y-4">
          <div
            class="relative rounded-lg border-2 border-dashed px-6 py-8 text-center transition-colors cursor-pointer"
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
            <UploadCloud class="mx-auto h-9 w-9 text-slate-400" />
            <p class="mt-2.5 text-sm font-medium text-slate-800">
              <template v-if="uploading && uploadProgress">
                <template v-if="uploadProgress.phase === 'hashing'">
                  正在校验缓存指纹 {{ uploadProgress.percent }}%...
                </template>
                <template v-else>
                  {{ uploadProgress.percent >= 100 ? '上传完成，正在识别文件类型...' : `正在上传 ${uploadProgress.percent}% · ${formatBytes(uploadProgress.loaded)} / ${formatBytes(uploadProgress.total)}` }}
                </template>
              </template>
              <template v-else-if="uploading">
                正在上传并识别文件类型...
              </template>
              <template v-else>
                拖拽文件到此处，或点击选择文件在新标签页预览
              </template>
            </p>
            <div v-if="uploading && uploadProgress" class="mt-3 mx-auto max-w-xs h-1.5 bg-slate-200 rounded-full overflow-hidden">
              <div
                class="h-full bg-slate-900 transition-all duration-150"
                :style="{ width: `${uploadProgress.percent}%` }"
              />
            </div>
            <p class="mt-1 text-xs text-slate-500">
              支持文档、表格、PDF、图片、音视频、代码、压缩包、CAD / 3D 等常见格式（≤ {{ config.maxUploadSizeMb }} MB）
            </p>
          </div>

          <div class="grid grid-cols-1 sm:grid-cols-3 gap-3">
            <div>
              <label class="block text-xs font-medium text-slate-600 mb-1">可选水印文本</label>
              <input
                v-model="watermark"
                type="text"
                placeholder="例如：内部资料 严禁外传"
                class="w-full rounded-lg border border-slate-200 px-3 py-1.5 text-sm focus:border-slate-900 focus:outline-none"
              />
            </div>
            <div>
              <label class="block text-xs font-medium text-slate-600 mb-1">可选默认高亮文字</label>
              <input
                v-model="highlight"
                type="text"
                placeholder="例如：重要条款"
                class="w-full rounded-lg border border-slate-200 px-3 py-1.5 text-sm focus:border-slate-900 focus:outline-none"
              />
            </div>
            <div>
              <label class="block text-xs font-medium text-slate-600 mb-1">可选 API Key（若服务端启用）</label>
              <input
                v-model="apiKey"
                type="password"
                placeholder="X-API-Key"
                class="w-full rounded-lg border border-slate-200 px-3 py-1.5 text-sm focus:border-slate-900 focus:outline-none"
              />
            </div>
          </div>

          <div v-if="errorMsg" class="rounded-lg bg-red-50 border border-red-200 px-3 py-2 text-xs text-red-700">
            {{ errorMsg }}
          </div>
        </div>

        <SupportedFormatsSection :enable-dwg-plugin="config.enableDwgPlugin" />
      </div>

      <!-- Tab 2: API Docs -->
      <div v-show="activeTab === 'docs'">
        <ApiDocsSection :max-upload-size-mb="config.maxUploadSizeMb" />
      </div>
    </main>
  </div>
</template>
