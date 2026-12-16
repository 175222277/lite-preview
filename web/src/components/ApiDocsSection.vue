<script setup lang="ts">
import { computed, ref } from 'vue'
import { BookOpen, Check, ChevronDown, ChevronUp, Copy, KeyRound, Terminal } from 'lucide-vue-next'
import { getCtxPath } from '@/api/client'

const props = defineProps<{
  maxUploadSizeMb: number
}>()

interface ParamDoc {
  name: string
  in: 'Path' | 'Query' | 'Header' | 'FormData' | 'Body'
  type: string
  required: boolean
  desc: string
}

interface ErrorDoc {
  status: string
  desc: string
}

interface EndpointDoc {
  id: string
  method: 'GET' | 'POST'
  path: string
  label: string
  summary: string
  auth?: boolean
  inputs: ParamDoc[]
  outputTitle: string
  outputExample: string
  errors: ErrorDoc[]
  curl: (baseUrl: string) => string
}

const expanded = ref(true)
const activeId = ref('upload')
const copiedKey = ref<string | null>(null)

const baseUrl = computed(() => {
  if (typeof window === 'undefined') return ''
  return `${window.location.origin}${getCtxPath()}`
})

const endpoints = computed<EndpointDoc[]>(() => [
  {
    id: 'upload',
    method: 'POST',
    path: '/api/v1/upload',
    label: '上传文件预览',
    summary: '通过 multipart/form-data 流式上传文件，返回文件元数据与预览页面地址；Office 类文档会自动异步预热 PDF 转换。',
    auth: true,
    inputs: [
      { name: 'file', in: 'FormData', type: 'File', required: true, desc: `待预览文件二进制流（当前上限 ${props.maxUploadSizeMb} MB）` },
      { name: 'watermark', in: 'FormData', type: 'string', required: false, desc: '可选水印文本（也支持通过 Query 参数 ?watermark= 传入）' },
      { name: 'X-API-Key', in: 'Header', type: 'string', required: false, desc: '服务端启用 API_SECRET 时必填（或使用 HMAC 签名头）' },
    ],
    outputTitle: '200 OK · application/json (UploadResponse)',
    outputExample: `{
  "id": "8f3c2a1b9e0d...",
  "filename": "report.docx",
  "size": 102400,
  "mime": "application/vnd.openxmlformats-officedocument.wordprocessingml.document",
  "mode": "docx",
  "canConvertPdf": true,
  "watermark": "内部资料",
  "previewUrl": "${getCtxPath()}/view/8f3c2a1b9e0d..."
}`,
    errors: [
      { status: '400', desc: 'Content-Type 非 multipart/form-data 或缺少 file 字段' },
      { status: '401', desc: '未提供有效的 X-API-Key 或 HMAC 签名' },
      { status: '413', desc: `文件体积超过服务端上限 (${props.maxUploadSizeMb} MB)` },
    ],
    curl: (base) =>
      `curl -X POST "${base}/api/v1/upload" \\\n  -H "X-API-Key: your_secret" \\\n  -F "watermark=内部资料" \\\n  -F "file=@./report.docx"`,
  },
  {
    id: 'onlinePreview',
    method: 'GET',
    path: '/onlinePreview',
    label: 'URL 直连预览',
    summary: '兼容 kkFileView 协议的 URL 预览入口：服务端拉取远程文件后 302 重定向到前端预览页 /view/:id。',
    auth: true,
    inputs: [
      { name: 'url', in: 'Query', type: 'string', required: true, desc: '目标文件 URL，支持明文 http(s):// 或 Base64 / URL-Safe Base64 编码' },
      { name: 'watermark', in: 'Query', type: 'string', required: false, desc: '可选水印文本' },
      { name: 'api_key', in: 'Query', type: 'string', required: false, desc: '启用 API_SECRET 时可通过 Query 传 api_key 或 ts + sig（也支持 Header）' },
    ],
    outputTitle: '302 Found · 重定向响应头',
    outputExample: `HTTP/1.1 302 Found
Location: ${getCtxPath()}/view/8f3c2a1b9e0d...`,
    errors: [
      { status: '400', desc: '缺少 url 参数或 URL 格式非法' },
      { status: '401', desc: '鉴权失败' },
      { status: '403', desc: '服务端已禁用远程 URL 拉取，或命中 SSRF 内网拦截策略' },
      { status: '413', desc: `远程文件超出大小上限 (${props.maxUploadSizeMb} MB)` },
      { status: '502', desc: '拉取远程文件失败' },
    ],
    curl: (base) =>
      `# url 支持明文或 Base64 编码\ncurl -i "${base}/onlinePreview?url=https%3A%2F%2Fexample.com%2Fdemo.pdf&watermark=%E5%86%85%E9%83%A8%E8%B5%84%E6%96%99"`,
  },
  {
    id: 'meta',
    method: 'GET',
    path: '/api/v1/preview/:id/meta',
    label: '获取元数据',
    summary: '根据会话 ID 查询文件的识别结果、渲染模式（mode）、是否支持转 PDF、水印及过期时间。',
    inputs: [
      { name: 'id', in: 'Path', type: 'string', required: true, desc: '上传或抽取接口返回的文件会话 ID' },
    ],
    outputTitle: '200 OK · application/json (FileMeta)',
    outputExample: `{
  "id": "8f3c2a1b9e0d...",
  "sha256": "e3b0c44298fc1c149afbf4c8996fb924...",
  "filename": "report.docx",
  "size": 102400,
  "mime": "application/vnd.openxmlformats-officedocument.wordprocessingml.document",
  "mode": "docx",
  "canConvertPdf": true,
  "watermark": "内部资料",
  "status": "ready",
  "createdAt": "2026-12-16T14:00:00Z",
  "expiresAt": "2026-12-17T14:00:00Z"
}`,
    errors: [
      { status: '404', desc: '预览会话不存在或已过期' },
    ],
    curl: (base) => `curl "${base}/api/v1/preview/<id>/meta"`,
  },
  {
    id: 'raw',
    method: 'GET',
    path: '/api/v1/file/:id/raw',
    label: '原文件流 / 下载',
    summary: '以流式方式输出原始文件，完整支持 HTTP Range（206 Partial Content）断点续传与音视频拖拽。',
    inputs: [
      { name: 'id', in: 'Path', type: 'string', required: true, desc: '文件会话 ID' },
      { name: 'download', in: 'Query', type: 'string', required: false, desc: '传 1 时响应头 Content-Disposition 为 attachment 触发下载，否则为 inline' },
      { name: 'Range', in: 'Header', type: 'string', required: false, desc: '可选字节分片请求，例如 bytes=0-1048575' },
    ],
    outputTitle: '200 OK / 206 Partial Content · 原始文件二进制流',
    outputExample: `Content-Type: <file-mime>
Content-Disposition: inline; filename*=UTF-8''report.docx
Accept-Ranges: bytes
ETag: "<sha256>"
Cache-Control: private, max-age=86400, immutable`,
    errors: [
      { status: '404', desc: '文件不存在或已过期' },
    ],
    curl: (base) => `curl -L "${base}/api/v1/file/<id>/raw?download=1" -o output.bin`,
  },
  {
    id: 'pdf',
    method: 'GET',
    path: '/api/v1/file/:id/pdf',
    label: '按需转 PDF 流',
    summary: '将支持转换的文档（Office/WPS/表格等）通过内嵌 Gotenberg 按需转换为 PDF 并流式返回（支持 Range）。',
    inputs: [
      { name: 'id', in: 'Path', type: 'string', required: true, desc: '文件会话 ID' },
      { name: 'singlePage', in: 'Query', type: 'boolean', required: false, desc: '表格类文档是否启用单页长图模式导出（true / false）' },
      { name: 'password', in: 'Query', type: 'string', required: false, desc: '加密文档的打开密码' },
      { name: 'watermark', in: 'Query', type: 'string', required: false, desc: '可选覆盖水印文本' },
    ],
    outputTitle: '200 OK / 206 Partial Content · application/pdf 二进制流',
    outputExample: `Content-Type: application/pdf
Content-Disposition: inline; filename*=UTF-8''report.pdf
Accept-Ranges: bytes`,
    errors: [
      { status: '400', desc: '文件类型不支持转 PDF 或文档损坏 (BAD_DOCUMENT)' },
      { status: '404', desc: '文件不存在或已过期' },
      { status: '422', desc: '文档过于复杂超出内存限制 (MEMORY_LIMIT_EXCEEDED)' },
      { status: '423', desc: '文档已加密或密码错误 (PASSWORD_REQUIRED)' },
      { status: '429 / 503', desc: '转换队列繁忙 (QUEUE_BUSY) 或引擎重启中 (ENGINE_UNAVAILABLE)' },
    ],
    curl: (base) => `curl -L "${base}/api/v1/file/<id>/pdf" -o converted.pdf`,
  },
  {
    id: 'archiveTree',
    method: 'GET',
    path: '/api/v1/archive/:id/tree',
    label: '压缩包目录树',
    summary: '零落盘解析 ZIP/RAR/7z/TAR 等压缩包结构，返回层级目录树。',
    inputs: [
      { name: 'id', in: 'Path', type: 'string', required: true, desc: '压缩包会话 ID' },
    ],
    outputTitle: '200 OK · application/json (ArchiveTreeResponse)',
    outputExample: `{
  "entries": [
    {
      "name": "docs",
      "path": "docs",
      "isDir": true,
      "size": 0,
      "children": [
        {
          "name": "readme.md",
          "path": "docs/readme.md",
          "isDir": false,
          "size": 2048,
          "ext": ".md"
        }
      ]
    }
  ]
}`,
    errors: [
      { status: '404', desc: '压缩包不存在或已过期' },
      { status: '422', desc: '压缩包条目数或解压后总体积超出安全限制' },
    ],
    curl: (base) => `curl "${base}/api/v1/archive/<id>/tree"`,
  },
  {
    id: 'archiveExtract',
    method: 'POST',
    path: '/api/v1/archive/:id/extract',
    label: '抽取压缩包条目',
    summary: '从压缩包中按路径安全抽取单个文件并生成独立预览会话，返回新会话的 id 与 previewUrl。',
    inputs: [
      { name: 'id', in: 'Path', type: 'string', required: true, desc: '压缩包会话 ID' },
      { name: 'path', in: 'Body', type: 'string', required: true, desc: 'JSON 请求体中的条目路径，例如 "docs/readme.md"' },
    ],
    outputTitle: '200 OK · application/json (UploadResponse)',
    outputExample: `{
  "id": "9c7e4d2a1f0b...",
  "filename": "readme.md",
  "size": 2048,
  "mime": "text/markdown",
  "mode": "markdown",
  "canConvertPdf": false,
  "previewUrl": "${getCtxPath()}/view/9c7e4d2a1f0b..."
}`,
    errors: [
      { status: '400', desc: '缺少 path 字段、非法路径穿越或目标为目录' },
      { status: '404', desc: '压缩包或指定条目不存在' },
      { status: '413', desc: '目标条目超出允许的最大体积' },
    ],
    curl: (base) =>
      `curl -X POST "${base}/api/v1/archive/<id>/extract" \\\n  -H "Content-Type: application/json" \\\n  -d '{"path":"docs/readme.md"}'`,
  },
  {
    id: 'config',
    method: 'GET',
    path: '/api/v1/config',
    label: '公开配置 / 健康检查',
    summary: '获取当前实例公开功能开关与上传大小限制；另提供 GET /healthz 检查服务与 Gotenberg 状态。',
    inputs: [],
    outputTitle: '200 OK · application/json (PublicConfig & /healthz)',
    outputExample: `// GET /api/v1/config
{
  "enableUploadUi": true,
  "maxUploadSizeMb": ${props.maxUploadSizeMb},
  "enableDwgPlugin": false
}

// GET /healthz
{ "status": "ok" }`,
    errors: [
      { status: '503', desc: '/healthz 在 Gotenberg 异常时返回 status: "degraded"' },
    ],
    curl: (base) => `curl "${base}/api/v1/config" && curl "${base}/healthz"`,
  },
])

const activeEndpoint = computed(() => {
  return endpoints.value.find((e) => e.id === activeId.value) || endpoints.value[0]
})

async function copyText(key: string, text: string) {
  try {
    await navigator.clipboard.writeText(text)
    copiedKey.value = key
    setTimeout(() => {
      if (copiedKey.value === key) copiedKey.value = null
    }, 1800)
  } catch {
    // Fallback ignored when clipboard is unavailable
  }
}
</script>

<template>
  <section class="rounded-2xl border border-slate-200 bg-white shadow-sm overflow-hidden">
    <!-- Header -->
    <div class="flex flex-wrap items-center justify-between gap-3 px-6 py-4 border-b border-slate-100 bg-slate-50/70">
      <div class="flex items-center gap-2.5">
        <div class="flex h-8 w-8 items-center justify-center rounded-lg bg-slate-900 text-white">
          <BookOpen class="h-4 w-4" />
        </div>
        <div>
          <div class="flex items-center gap-2">
            <h2 class="text-sm font-semibold text-slate-900">开发者 API 对接文档</h2>
            <span class="rounded-full bg-slate-200/80 px-2 py-0.5 text-[11px] font-medium text-slate-700">REST / HTTP</span>
          </div>
          <p class="text-xs text-slate-500">
            Base URL:
            <code class="font-mono text-slate-700">{{ baseUrl || '/' }}</code>
          </p>
        </div>
      </div>

      <div class="flex items-center gap-2">
        <button
          v-if="baseUrl"
          type="button"
          class="inline-flex items-center gap-1 rounded-lg border border-slate-200 bg-white px-2.5 py-1.5 text-xs font-medium text-slate-700 hover:bg-slate-50 transition-colors cursor-pointer"
          @click="copyText('base', baseUrl)"
        >
          <Check v-if="copiedKey === 'base'" class="h-3.5 w-3.5 text-emerald-600" />
          <Copy v-else class="h-3.5 w-3.5 text-slate-400" />
          <span>{{ copiedKey === 'base' ? '已复制 Base URL' : '复制 Base URL' }}</span>
        </button>
        <button
          type="button"
          class="inline-flex items-center gap-1 rounded-lg border border-slate-200 bg-white px-2.5 py-1.5 text-xs font-medium text-slate-700 hover:bg-slate-50 transition-colors cursor-pointer"
          @click="expanded = !expanded"
        >
          <span>{{ expanded ? '收起' : '展开' }}</span>
          <ChevronUp v-if="expanded" class="h-3.5 w-3.5 text-slate-500" />
          <ChevronDown v-else class="h-3.5 w-3.5 text-slate-500" />
        </button>
      </div>
    </div>

    <div v-if="expanded" class="p-6 space-y-5">
      <!-- Auth Note -->
      <div class="flex items-start gap-2.5 rounded-xl border border-amber-200/80 bg-amber-50/70 px-3.5 py-2.5 text-xs text-amber-900">
        <KeyRound class="h-4 w-4 text-amber-600 shrink-0 mt-0.5" />
        <div class="space-y-0.5 leading-relaxed">
          <p class="font-medium">鉴权说明（仅当服务端配置 <code class="font-mono">API_SECRET</code> 时启用）</p>
          <p class="text-amber-800/90">
            受保护接口（<code class="font-mono">POST /api/v1/upload</code>、<code class="font-mono">GET /onlinePreview</code>）支持两种方式：
            1) Header <code class="font-mono">X-API-Key: &lt;secret&gt;</code>（或 Query <code class="font-mono">api_key</code>）；
            2) HMAC-SHA256 签名：Header <code class="font-mono">X-Timestamp</code>（Unix 秒，±5 分钟有效）+ <code class="font-mono">X-Signature</code>（或 Query <code class="font-mono">ts</code> + <code class="font-mono">sig</code>），签名原文为 <code class="font-mono">&lt;timestamp&gt;\n&lt;METHOD&gt;\n&lt;path&gt;</code>。
          </p>
        </div>
      </div>

      <!-- Endpoint Tabs -->
      <div class="flex flex-wrap gap-1.5">
        <button
          v-for="ep in endpoints"
          :key="ep.id"
          type="button"
          class="inline-flex items-center gap-1.5 rounded-lg border px-2.5 py-1.5 text-xs font-medium transition-colors cursor-pointer"
          :class="
            activeId === ep.id
              ? 'border-slate-900 bg-slate-900 text-white'
              : 'border-slate-200 bg-white text-slate-700 hover:border-slate-300 hover:bg-slate-50'
          "
          @click="activeId = ep.id"
        >
          <span
            class="rounded px-1 py-0.5 text-[10px] font-bold leading-none"
            :class="
              activeId === ep.id
                ? 'bg-white/20 text-white'
                : ep.method === 'POST'
                  ? 'bg-blue-50 text-blue-700'
                  : 'bg-emerald-50 text-emerald-700'
            "
          >
            {{ ep.method }}
          </span>
          <span>{{ ep.label }}</span>
        </button>
      </div>

      <!-- Active Endpoint Detail -->
      <div class="rounded-xl border border-slate-200 bg-slate-50/50 p-4 space-y-4">
        <!-- URL Bar -->
        <div class="flex flex-wrap items-center justify-between gap-2">
          <div class="flex flex-wrap items-center gap-2 min-w-0">
            <span
              class="rounded-md px-2 py-0.5 text-xs font-bold"
              :class="activeEndpoint.method === 'POST' ? 'bg-blue-100 text-blue-800' : 'bg-emerald-100 text-emerald-800'"
            >
              {{ activeEndpoint.method }}
            </span>
            <code class="font-mono text-xs sm:text-sm font-semibold text-slate-900 break-all">
              {{ baseUrl }}{{ activeEndpoint.path }}
            </code>
            <span
              v-if="activeEndpoint.auth"
              class="rounded-full bg-amber-100 px-2 py-0.5 text-[10px] font-medium text-amber-800"
            >
              支持鉴权
            </span>
          </div>
          <button
            type="button"
            class="inline-flex items-center gap-1 rounded-md border border-slate-200 bg-white px-2 py-1 text-[11px] font-medium text-slate-600 hover:bg-slate-50 cursor-pointer shrink-0"
            @click="copyText(`url-${activeEndpoint.id}`, `${baseUrl}${activeEndpoint.path}`)"
          >
            <Check v-if="copiedKey === `url-${activeEndpoint.id}`" class="h-3 w-3 text-emerald-600" />
            <Copy v-else class="h-3 w-3 text-slate-400" />
            <span>{{ copiedKey === `url-${activeEndpoint.id}` ? '已复制' : '复制 URL' }}</span>
          </button>
        </div>

        <p class="text-xs text-slate-600 leading-relaxed">
          {{ activeEndpoint.summary }}
        </p>

        <!-- Inputs -->
        <div class="space-y-2">
          <h3 class="text-xs font-semibold text-slate-800">输入参数</h3>
          <div v-if="activeEndpoint.inputs.length === 0" class="rounded-lg border border-slate-200 bg-white px-3 py-2 text-xs text-slate-500">
            无需请求参数。
          </div>
          <div v-else class="overflow-x-auto rounded-lg border border-slate-200 bg-white">
            <table class="w-full text-left text-xs">
              <thead class="bg-slate-50 text-slate-500 border-b border-slate-200">
                <tr>
                  <th class="px-3 py-2 font-medium">参数名</th>
                  <th class="px-3 py-2 font-medium">位置</th>
                  <th class="px-3 py-2 font-medium">类型</th>
                  <th class="px-3 py-2 font-medium">必填</th>
                  <th class="px-3 py-2 font-medium">说明</th>
                </tr>
              </thead>
              <tbody class="divide-y divide-slate-100 text-slate-700">
                <tr v-for="param in activeEndpoint.inputs" :key="`${param.in}-${param.name}`">
                  <td class="px-3 py-2 font-mono font-medium text-slate-900 whitespace-nowrap">{{ param.name }}</td>
                  <td class="px-3 py-2 whitespace-nowrap">
                    <span class="rounded bg-slate-100 px-1.5 py-0.5 text-[11px] text-slate-600">{{ param.in }}</span>
                  </td>
                  <td class="px-3 py-2 font-mono text-slate-600 whitespace-nowrap">{{ param.type }}</td>
                  <td class="px-3 py-2 whitespace-nowrap">
                    <span v-if="param.required" class="text-red-600 font-medium">是</span>
                    <span v-else class="text-slate-400">否</span>
                  </td>
                  <td class="px-3 py-2 text-slate-600">{{ param.desc }}</td>
                </tr>
              </tbody>
            </table>
          </div>
        </div>

        <!-- Output -->
        <div class="space-y-2">
          <div class="flex items-center justify-between">
            <h3 class="text-xs font-semibold text-slate-800">输出响应</h3>
            <span class="text-[11px] font-mono text-slate-500">{{ activeEndpoint.outputTitle }}</span>
          </div>
          <pre class="rounded-lg bg-slate-900 p-3 text-xs text-slate-100 overflow-x-auto leading-relaxed"><code>{{ activeEndpoint.outputExample }}</code></pre>
        </div>

        <!-- Errors -->
        <div v-if="activeEndpoint.errors.length > 0" class="space-y-1.5">
          <h3 class="text-xs font-semibold text-slate-800">常见状态码</h3>
          <div class="flex flex-wrap gap-2">
            <div
              v-for="err in activeEndpoint.errors"
              :key="err.status"
              class="inline-flex items-center gap-1.5 rounded-md border border-slate-200 bg-white px-2.5 py-1 text-[11px] text-slate-600"
            >
              <span class="font-mono font-semibold text-slate-900">{{ err.status }}</span>
              <span>{{ err.desc }}</span>
            </div>
          </div>
        </div>

        <!-- cURL Example -->
        <div class="space-y-2">
          <div class="flex items-center justify-between">
            <div class="flex items-center gap-1.5 text-xs font-semibold text-slate-800">
              <Terminal class="h-3.5 w-3.5 text-slate-500" />
              <span>调用示例 (cURL)</span>
            </div>
            <button
              type="button"
              class="inline-flex items-center gap-1 rounded-md border border-slate-200 bg-white px-2 py-1 text-[11px] font-medium text-slate-600 hover:bg-slate-50 cursor-pointer"
              @click="copyText(`curl-${activeEndpoint.id}`, activeEndpoint.curl(baseUrl))"
            >
              <Check v-if="copiedKey === `curl-${activeEndpoint.id}`" class="h-3 w-3 text-emerald-600" />
              <Copy v-else class="h-3 w-3 text-slate-400" />
              <span>{{ copiedKey === `curl-${activeEndpoint.id}` ? '已复制' : '复制命令' }}</span>
            </button>
          </div>
          <pre class="rounded-lg bg-slate-900 p-3 text-xs text-emerald-300 overflow-x-auto leading-relaxed"><code>{{ activeEndpoint.curl(baseUrl) }}</code></pre>
        </div>
      </div>
    </div>
  </section>
</template>
