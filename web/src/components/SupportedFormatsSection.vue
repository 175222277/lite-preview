<script setup lang="ts">
import { computed, ref } from 'vue'
import { Search, X } from 'lucide-vue-next'

const props = defineProps<{
  enableDwgPlugin: boolean
}>()

interface FormatCategory {
  id: string
  title: string
  badge: string
  note?: string
  formats: string[]
}

const activeCategoryId = ref('office')
const query = ref('')

const categories = computed<FormatCategory[]>(() => [
  {
    id: 'office',
    title: 'Office 文档',
    badge: '原生渲染 / 转 PDF',
    note: 'docx / dotx / 表格支持前端直出及按需转 PDF；doc / ppt / pptx / odt / odp / rtf / vsd / vsdx 通过内嵌 Gotenberg 转 PDF',
    formats: ['pdf', 'doc', 'docx', 'dotx', 'xls', 'xlsx', 'csv', 'ppt', 'pptx', 'odt', 'ods', 'odp', 'rtf', 'vsd', 'vsdx', 'ofd', 'epub'],
  },
  {
    id: 'image',
    title: '图片图像',
    badge: '缩放 / 旋转 / 镜像',
    note: '常规图片支持缩放旋转镜像；psd / tif / heic 前端解析；wmf / emf / eps 转 PDF；svg 沙箱渲染',
    formats: ['jpg', 'jpeg', 'png', 'gif', 'webp', 'bmp', 'ico', 'svg', 'tif', 'tiff', 'psd', 'heic', 'heif', 'wmf', 'emf', 'eps'],
  },
  {
    id: '3d-cad',
    title: '3D / CAD',
    badge: 'WebGL 交互浏览',
    note: props.enableDwgPlugin
      ? '当前实例已开启 DWG 插件支持'
      : 'dxf 默认支持；dwg 需服务端开启 ENABLE_DWG_PLUGIN=true',
    formats: [
      'obj', 'stl', 'gltf', 'glb', 'fbx', '3ds', 'step', 'stp', 'iges', 'igs', 'ifc',
      'dxf',
      props.enableDwgPlugin ? 'dwg (已开启)' : 'dwg (需开启插件)',
    ],
  },
  {
    id: 'archive',
    title: '压缩包',
    badge: '零落盘目录树 + 单文件抽取',
    formats: ['zip', 'rar', '7z', 'tar', 'gz', 'tgz', 'tar.gz', 'jar'],
  },
  {
    id: 'media',
    title: '音视频',
    badge: 'Range 直出 / HLS / FLV',
    note: '轻量单镜像不内置 FFmpeg 转码，不支持 avi / rmvb / wmv / swf',
    formats: ['mp4', 'webm', 'mp3', 'wav', 'ogg', 'flv', 'ts', 'm3u8'],
  },
  {
    id: 'diagram-mail',
    title: '导图 / 邮件',
    badge: '专用解析器',
    formats: ['xmind', 'bpmn', 'eml', 'msg'],
  },
  {
    id: 'code-text',
    title: '代码 / 文本',
    badge: '语法高亮 + 任意 text/*',
    note: 'html / htm 默认沙箱网页渲染并支持一键切换源码；其余文本文件支持代码高亮预览',
    formats: [
      'md', 'markdown', 'txt', 'log', 'json', 'jsonl', 'xml', 'yaml', 'yml', 'toml',
      'ini', 'conf', 'cfg', 'env', 'sql', 'go', 'java', 'kt', 'py', 'js', 'mjs', 'cjs',
      'ts', 'tsx', 'jsx', 'vue', 'html', 'htm', 'css', 'scss', 'less', 'sh', 'bash',
      'zsh', 'ps1', 'c', 'h', 'cpp', 'hpp', 'cc', 'rs', 'rb', 'php', 'swift',
      'dockerfile', 'makefile', 'gitignore', 'properties', 'graphql', 'proto', 'diff', 'patch',
    ],
  },
])

const normalizedQuery = computed(() => query.value.trim().toLowerCase().replace(/^\./, ''))

const activeCategory = computed(() => {
  return categories.value.find((c) => c.id === activeCategoryId.value) || categories.value[0]
})

const searchResults = computed(() => {
  const q = normalizedQuery.value
  if (!q) return []
  return categories.value
    .map((cat) => ({
      ...cat,
      formats: cat.formats.filter((f) => f.toLowerCase().includes(q)),
    }))
    .filter((cat) => cat.formats.length > 0 || cat.title.toLowerCase().includes(q))
})
</script>

<template>
  <section class="rounded-xl border border-slate-200 bg-white shadow-xs overflow-hidden">
    <!-- Header + Search -->
    <div class="flex flex-wrap items-center justify-between gap-3 px-5 py-3.5 border-b border-slate-100">
      <div class="flex items-center gap-2">
        <h2 class="text-sm font-semibold text-slate-900">支持文件格式</h2>
        <span class="text-xs text-slate-400">· 魔数与扩展名双重识别</span>
      </div>

      <div class="relative w-full sm:w-64">
        <Search class="pointer-events-none absolute left-2.5 top-1/2 h-3.5 w-3.5 -translate-y-1/2 text-slate-400" />
        <input
          v-model="query"
          type="text"
          placeholder="搜索格式，如 docx、dwg、ofd..."
          class="w-full rounded-lg border border-slate-200 bg-slate-50/70 pl-8 pr-7 py-1.5 text-xs text-slate-800 placeholder:text-slate-400 focus:border-slate-900 focus:bg-white focus:outline-none"
        />
        <button
          v-if="query"
          type="button"
          class="absolute right-2 top-1/2 -translate-y-1/2 text-slate-400 hover:text-slate-600 cursor-pointer"
          aria-label="清空搜索"
          @click="query = ''"
        >
          <X class="h-3.5 w-3.5" />
        </button>
      </div>
    </div>

    <!-- Search Results Mode -->
    <div v-if="normalizedQuery" class="p-5 space-y-3">
      <div v-if="searchResults.length === 0" class="py-4 text-center text-xs text-slate-500">
        未找到匹配「{{ query }}」的支持格式。
      </div>
      <div v-else class="space-y-3">
        <div
          v-for="cat in searchResults"
          :key="cat.id"
          class="rounded-lg border border-slate-200 bg-slate-50/50 p-3 space-y-2"
        >
          <div class="flex items-center justify-between gap-2">
            <span class="text-xs font-semibold text-slate-800">{{ cat.title }}</span>
            <span class="text-[11px] text-slate-500">{{ cat.badge }}</span>
          </div>
          <div class="flex flex-wrap gap-1.5">
            <span
              v-for="fmt in cat.formats"
              :key="fmt"
              class="rounded border border-slate-200 bg-white px-2 py-0.5 font-mono text-[11px] text-slate-700"
            >
              .{{ fmt }}
            </span>
          </div>
        </div>
      </div>
    </div>

    <!-- Category Tabs Mode -->
    <div v-else>
      <div class="flex items-center gap-1 overflow-x-auto border-b border-slate-100 bg-slate-50/60 px-4 py-2">
        <button
          v-for="cat in categories"
          :key="cat.id"
          type="button"
          class="shrink-0 inline-flex items-center gap-1.5 rounded-md px-2.5 py-1.5 text-xs font-medium transition-colors cursor-pointer"
          :class="
            activeCategoryId === cat.id
              ? 'bg-slate-900 text-white'
              : 'text-slate-600 hover:bg-white hover:text-slate-900'
          "
          @click="activeCategoryId = cat.id"
        >
          <span>{{ cat.title }}</span>
          <span
            class="text-[10px] tabular-nums"
            :class="activeCategoryId === cat.id ? 'text-slate-300' : 'text-slate-400'"
          >
            {{ cat.formats.length }}
          </span>
        </button>
      </div>

      <div class="p-5 space-y-3">
        <div class="flex flex-wrap items-center justify-between gap-2">
          <span class="text-xs font-medium text-slate-700">{{ activeCategory.badge }}</span>
          <span v-if="activeCategory.note" class="text-[11px] text-slate-500">
            {{ activeCategory.note }}
          </span>
        </div>

        <div class="flex flex-wrap gap-1.5">
          <span
            v-for="fmt in activeCategory.formats"
            :key="fmt"
            class="rounded-md border border-slate-200 bg-slate-50/70 px-2 py-0.5 font-mono text-[11px] text-slate-700"
          >
            .{{ fmt }}
          </span>
        </div>
      </div>
    </div>
  </section>
</template>
