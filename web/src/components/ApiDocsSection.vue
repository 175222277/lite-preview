<script setup lang="ts">
import { computed, ref } from 'vue'
import { Check, ChevronDown, ChevronUp, Copy, Terminal } from 'lucide-vue-next'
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

interface ReturnFieldDoc {
  name: string
  type: string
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
  inputs: ParamDoc[]
  outputTitle: string
  outputExample: string
  errors: ErrorDoc[]
  curl: (baseUrl: string) => string
}

interface PrimaryMethodDoc {
  id: 'onlinePreview' | 'upload'
  tabLabel: string
  method: 'GET' | 'POST'
  path: string
  summary: string
  notes: string[]
  inputs: ParamDoc[]
  outputs?: ReturnFieldDoc[]
  outputTitle: string
  outputExample: string
  exampleTitle: string
  exampleCode: string
  copyExampleLabel: string
  errors: ErrorDoc[]
}

const activePrimaryId = ref<'onlinePreview' | 'upload'>('onlinePreview')
const showMore = ref(false)
const activeExtraId = ref('meta')
const copiedKey = ref<string | null>(null)

const baseUrl = computed(() => {
  if (typeof window === 'undefined') return ''
  return `${window.location.origin}${getCtxPath()}`
})

const primaryMethods = computed<PrimaryMethodDoc[]>(() => {
  const base = baseUrl.value
  const ctxPath = getCtxPath()
  const directExampleUrl = `${base}/onlinePreview?url=https%3A%2F%2Fexample.com%2Fdemo.pdf`

  return [
    {
      id: 'onlinePreview',
      tabLabel: '方式一：URL 直连预览',
      method: 'GET',
      path: '/onlinePreview',
      summary:
        '兼容 kkFileView 协议的免对接直连入口：直接在浏览器打开或嵌入 iframe，服务端拉取远程文件并落盘去重后，自动 302 重定向到前端预览页 /view/:id。',
      notes: [
        '前置配置：服务端需设置 ENABLE_URL_FETCH=true；生产环境建议配置 URL_ALLOW_HOSTS 限制可拉取的域名/IP/CIDR（内置 SSRF 防护默认拦截内网/回环 IP；内网拉取可将目标 IP/CIDR 加入 URL_ALLOW_HOSTS 或设置 URL_ALLOW_PRIVATE=true）。',
        '缓存机制：文件落盘后与上传接口共享 SHA-256 去重、转换 PDF 缓存及浏览器 HTTP 强缓存；但每次访问 /onlinePreview 仍会回源拉取最新内容。',
      ],
      inputs: [
        {
          name: 'url',
          in: 'Query',
          type: 'string',
          required: true,
          desc: '目标文件 URL，支持 URL 编码后的明文 http(s):// 或 Base64 / URL-Safe Base64 编码',
        },
        {
          name: 'watermark',
          in: 'Query',
          type: 'string',
          required: false,
          desc: '可选水印文本',
        },
        {
          name: 'highlight',
          in: 'Query',
          type: 'string',
          required: false,
          desc: '可选默认检索高亮文字（透传至 /view/:id?highlight=...；可搭配 highlightAll、caseSensitive、matchDiacritics、wholeWord）',
        },
        {
          name: 'api_key',
          in: 'Query',
          type: 'string',
          required: false,
          desc: '仅当服务端配置 API_SECRET 时必填；支持 Query 传 api_key 或 ts + sig（也支持 Header）',
        },
      ],
      outputTitle: '302 Found · 重定向响应头',
      outputExample: `HTTP/1.1 302 Found\nLocation: ${ctxPath}/view/8f3c2a1b9e0d...`,
      exampleTitle: '浏览器直连 / cURL 示例',
      exampleCode: `# 1. 浏览器直接打开或用于 <iframe src="...">\n${directExampleUrl}\n\n# 2. cURL 调试查看 302 重定向（加 -L 可跟随跳转到预览页）\ncurl -i "${directExampleUrl}"`,
      copyExampleLabel: '复制示例',
      errors: [
        { status: '400', desc: '缺少 url 参数或 URL 格式非法' },
        { status: '401', desc: '未提供有效的 api_key 或 HMAC 签名' },
        { status: '403', desc: '未开启 ENABLE_URL_FETCH、域名不在白名单或命中 SSRF 内网拦截' },
        { status: '413', desc: `远程文件体积超过服务端上限 (${props.maxUploadSizeMb} MB)` },
        { status: '502', desc: '拉取远程文件失败或超时' },
      ],
    },
    {
      id: 'upload',
      tabLabel: '方式二：文件上传预览',
      method: 'POST',
      path: '/api/v1/upload',
      summary:
        '通过 multipart/form-data 流式上传文件，返回元数据与预览地址 previewUrl，适合内网文件、带鉴权的文件或前端直传场景。',
      notes: [
        '秒传与预热：前端上传前可先调 POST /api/v1/upload/check（传 sha256、size、filename）实现秒传去重；对于 .doc / .ppt / .pptx 会自动异步预热 PDF 转换。',
        '内网安全：若待预览文件位于内网（如 10.x / 192.168.x）且受限于 SSRF 策略无法通过 URL 直连拉取，请使用本接口由调用方主动推送文件流。',
      ],
      inputs: [
        {
          name: 'file',
          in: 'FormData',
          type: 'File',
          required: true,
          desc: `待预览文件二进制流（当前上限 ${props.maxUploadSizeMb} MB）`,
        },
        {
          name: 'watermark',
          in: 'FormData',
          type: 'string',
          required: false,
          desc: '可选水印文本（也支持通过 Query 参数 ?watermark= 传入）',
        },
        {
          name: 'highlight',
          in: 'FormData',
          type: 'string',
          required: false,
          desc: '可选默认检索高亮文字（返回 previewUrl 将自动附带 ?highlight=...；支持同步传入 highlightAll/caseSensitive/matchDiacritics/wholeWord）',
        },
        {
          name: 'X-API-Key',
          in: 'Header',
          type: 'string',
          required: false,
          desc: '仅当服务端配置 API_SECRET 时必填（也支持 X-Timestamp + X-Signature HMAC 签名）',
        },
      ],
      outputs: [
        { name: 'id', type: 'string', desc: '文件会话唯一 ID' },
        { name: 'filename', type: 'string', desc: '识别后的文件名' },
        { name: 'size', type: 'number', desc: '文件大小（字节）' },
        { name: 'mime', type: 'string', desc: '识别出的 MIME 类型' },
        { name: 'mode', type: 'string', desc: '前端渲染模式（如 pdf、docx、excel、image、archive、code 等）' },
        { name: 'canConvertPdf', type: 'boolean', desc: '是否支持按需转 PDF' },
        { name: 'watermark', type: 'string', desc: '生效的水印文本（未传时省略）' },
        { name: 'previewUrl', type: 'string', desc: '前端预览页路径，直接跳转或嵌入 iframe 即可打开预览' },
      ],
      outputTitle: '200 OK · application/json',
      outputExample: `{
  "id": "8f3c2a1b9e0d...",
  "filename": "report.docx",
  "size": 102400,
  "mime": "application/vnd.openxmlformats-officedocument.wordprocessingml.document",
  "mode": "docx",
  "canConvertPdf": true,
  "watermark": "内部资料",
  "previewUrl": "${ctxPath}/view/8f3c2a1b9e0d..."
}`,
      exampleTitle: '调用示例 (cURL)',
      exampleCode: `curl -X POST "${base}/api/v1/upload" \\\n  -F "file=@./report.docx" \\\n  -F "watermark=内部资料"`,
      copyExampleLabel: '复制命令',
      errors: [
        { status: '400', desc: 'Content-Type 非 multipart/form-data 或缺少 file 字段' },
        { status: '401', desc: '未提供有效的 X-API-Key 或 HMAC 签名' },
        { status: '413', desc: `文件体积超过服务端上限 (${props.maxUploadSizeMb} MB)` },
      ],
    },
  ]
})

const activePrimaryMethod = computed(() => {
  return primaryMethods.value.find((m) => m.id === activePrimaryId.value) || primaryMethods.value[0]
})

const extraEndpoints = computed<EndpointDoc[]>(() => [
  {
    id: 'meta',
    method: 'GET',
    path: '/api/v1/preview/:id/meta',
    label: '获取元数据',
    summary: '根据会话 ID 查询文件的识别结果、渲染模式（mode）、是否支持转 PDF、水印及过期时间。',
    inputs: [
      { name: 'id', in: 'Path', type: 'string', required: true, desc: '上传或抽取接口返回的文件会话 ID' },
    ],
    outputTitle: '200 OK · application/json',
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
    errors: [{ status: '404', desc: '预览会话不存在或已过期' }],
    curl: (base) => `curl "${base}/api/v1/preview/<id>/meta"`,
  },
  {
    id: 'raw',
    method: 'GET',
    path: '/api/v1/file/:id/raw',
    label: '原文件流 / 下载',
    summary: '流式输出原始文件，支持 HTTP Range（206 Partial Content）断点续传与音视频拖拽。',
    inputs: [
      { name: 'id', in: 'Path', type: 'string', required: true, desc: '文件会话 ID' },
      { name: 'download', in: 'Query', type: 'string', required: false, desc: '传 1 时触发下载（attachment），否则为 inline' },
      { name: 'Range', in: 'Header', type: 'string', required: false, desc: '可选字节分片请求，例如 bytes=0-1048575' },
    ],
    outputTitle: '200 OK / 206 Partial Content · 原始文件二进制流',
    outputExample: `Content-Type: <file-mime>\nContent-Disposition: inline; filename*=UTF-8''report.docx\nAccept-Ranges: bytes`,
    errors: [{ status: '404', desc: '文件不存在或已过期' }],
    curl: (base) => `curl -L "${base}/api/v1/file/<id>/raw?download=1" -o output.bin`,
  },
  {
    id: 'pdf',
    method: 'GET',
    path: '/api/v1/file/:id/pdf',
    label: '按需转 PDF 流',
    summary: '将支持转换的文档（Office/WPS/表格等）通过内嵌 Gotenberg 按需转换为 PDF 并流式返回。',
    inputs: [
      { name: 'id', in: 'Path', type: 'string', required: true, desc: '文件会话 ID' },
      { name: 'singlePage', in: 'Query', type: 'boolean', required: false, desc: '表格类文档是否启用单页长图模式导出' },
      { name: 'password', in: 'Query', type: 'string', required: false, desc: '加密文档的打开密码' },
      { name: 'watermark', in: 'Query', type: 'string', required: false, desc: '可选覆盖水印文本' },
    ],
    outputTitle: '200 OK / 206 Partial Content · application/pdf',
    outputExample: `Content-Type: application/pdf\nContent-Disposition: inline; filename*=UTF-8''report.pdf`,
    errors: [
      { status: '400', desc: '不支持转 PDF 或文档损坏' },
      { status: '404', desc: '文件不存在或已过期' },
      { status: '422', desc: '文档过于复杂超出内存限制' },
      { status: '423', desc: '文档已加密或密码错误' },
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
    outputTitle: '200 OK · application/json',
    outputExample: `{
  "entries": [
    {
      "name": "docs",
      "path": "docs",
      "isDir": true,
      "size": 0,
      "children": [
        { "name": "readme.md", "path": "docs/readme.md", "isDir": false, "size": 2048, "ext": ".md" }
      ]
    }
  ]
}`,
    errors: [
      { status: '404', desc: '压缩包不存在或已过期' },
      { status: '422', desc: '条目数或解压后总体积超出安全限制' },
    ],
    curl: (base) => `curl "${base}/api/v1/archive/<id>/tree"`,
  },
  {
    id: 'archiveExtract',
    method: 'POST',
    path: '/api/v1/archive/:id/extract',
    label: '抽取压缩包条目',
    summary: '从压缩包中按路径抽取单个文件并生成独立预览会话，返回新会话的 id 与 previewUrl。',
    inputs: [
      { name: 'id', in: 'Path', type: 'string', required: true, desc: '压缩包会话 ID' },
      { name: 'path', in: 'Body', type: 'string', required: true, desc: 'JSON 请求体中的条目路径，例如 "docs/readme.md"' },
    ],
    outputTitle: '200 OK · application/json',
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
      { status: '400', desc: '缺少 path 字段或非法路径' },
      { status: '404', desc: '压缩包或指定条目不存在' },
    ],
    curl: (base) =>
      `curl -X POST "${base}/api/v1/archive/<id>/extract" \\\n  -H "Content-Type: application/json" \\\n  -d '{"path":"docs/readme.md"}'`,
  },
  {
    id: 'config',
    method: 'GET',
    path: '/api/v1/config',
    label: '公开配置 / 健康检查',
    summary: '获取公开功能开关与上传大小限制；另提供 GET /healthz 检查服务与 Gotenberg 状态。',
    inputs: [],
    outputTitle: '200 OK · application/json',
    outputExample: `// GET /api/v1/config\n{\n  "enableUploadUi": true,\n  "maxUploadSizeMb": ${props.maxUploadSizeMb},\n  "enableDwgPlugin": false,\n  "ocrAvailable": true\n}\n\n// GET /healthz\n{ "status": "ok" }`,
    errors: [{ status: '503', desc: '/healthz 在 Gotenberg 异常时返回 status: "degraded"' }],
    curl: (base) => `curl "${base}/api/v1/config" && curl "${base}/healthz"`,
  },
])

const activeExtraEndpoint = computed(() => {
  return extraEndpoints.value.find((e) => e.id === activeExtraId.value) || extraEndpoints.value[0]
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
  <div class="space-y-4">
    <!-- Primary Preview Integration Tabs: URL Direct Preview (default) & Upload Preview -->
    <section class="rounded-xl border border-slate-200 bg-white shadow-xs overflow-hidden">
      <!-- Tab Bar -->
      <div class="flex flex-wrap items-center justify-between gap-3 border-b border-slate-200 bg-slate-50/80 px-5 py-3">
        <div class="inline-flex flex-wrap items-center gap-1 rounded-lg bg-slate-200/70 p-1" role="tablist" aria-label="预览接入方式">
          <button
            v-for="item in primaryMethods"
            :key="item.id"
            type="button"
            role="tab"
            :aria-selected="activePrimaryId === item.id"
            class="inline-flex items-center gap-2 rounded-md px-3 py-1.5 text-xs font-medium transition-colors cursor-pointer"
            :class="
              activePrimaryId === item.id
                ? 'bg-white text-slate-900 shadow-xs'
                : 'text-slate-600 hover:text-slate-900'
            "
            @click="activePrimaryId = item.id"
          >
            <span
              class="rounded px-1.5 py-0.5 text-[10px] font-bold leading-none"
              :class="item.method === 'POST' ? 'bg-blue-100 text-blue-800' : 'bg-emerald-100 text-emerald-800'"
            >
              {{ item.method }}
            </span>
            <span>{{ item.tabLabel }}</span>
          </button>
        </div>

        <span class="text-[11px] text-slate-500">
          支持直连 URL 与流式上传两种接入方式
        </span>
      </div>

      <!-- Active Tab Content -->
      <div class="p-5 sm:p-6 space-y-5">
        <div class="flex flex-wrap items-center justify-between gap-3 pb-4 border-b border-slate-100">
          <div class="space-y-1 min-w-0">
            <div class="flex flex-wrap items-center gap-2">
              <span
                class="rounded px-2 py-0.5 text-xs font-bold"
                :class="activePrimaryMethod.method === 'POST' ? 'bg-blue-100 text-blue-800' : 'bg-emerald-100 text-emerald-800'"
              >
                {{ activePrimaryMethod.method }}
              </span>
              <code class="font-mono text-sm font-semibold text-slate-900 break-all">
                {{ baseUrl }}{{ activePrimaryMethod.path }}
              </code>
            </div>
            <p class="text-xs text-slate-600">
              {{ activePrimaryMethod.summary }}
            </p>
          </div>

          <button
            type="button"
            class="inline-flex items-center gap-1 rounded-lg border border-slate-200 bg-white px-2.5 py-1.5 text-xs font-medium text-slate-700 hover:bg-slate-50 cursor-pointer shrink-0"
            @click="copyText(`primary-url-${activePrimaryMethod.id}`, `${baseUrl}${activePrimaryMethod.path}`)"
          >
            <Check v-if="copiedKey === `primary-url-${activePrimaryMethod.id}`" class="h-3.5 w-3.5 text-emerald-600" />
            <Copy v-else class="h-3.5 w-3.5 text-slate-400" />
            <span>{{ copiedKey === `primary-url-${activePrimaryMethod.id}` ? '已复制 URL' : '复制接口地址' }}</span>
          </button>
        </div>

        <!-- Notes -->
        <div v-if="activePrimaryMethod.notes.length > 0" class="rounded-lg border border-slate-200 bg-slate-50 px-3.5 py-2.5 space-y-1">
          <p v-for="note in activePrimaryMethod.notes" :key="note" class="text-xs text-slate-600 leading-relaxed">
            · {{ note }}
          </p>
        </div>

        <!-- Inputs -->
        <div class="space-y-2">
          <h3 class="text-xs font-semibold text-slate-900">输入参数</h3>
          <div class="overflow-x-auto rounded-lg border border-slate-200">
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
                <tr v-for="param in activePrimaryMethod.inputs" :key="`${param.in}-${param.name}`">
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

        <!-- Outputs Table (when endpoint returns structured JSON fields) -->
        <div v-if="activePrimaryMethod.outputs && activePrimaryMethod.outputs.length > 0" class="space-y-2">
          <div class="flex items-center justify-between">
            <h3 class="text-xs font-semibold text-slate-900">返回参数</h3>
            <span class="text-[11px] font-mono text-slate-500">{{ activePrimaryMethod.outputTitle }}</span>
          </div>
          <div class="overflow-x-auto rounded-lg border border-slate-200">
            <table class="w-full text-left text-xs">
              <thead class="bg-slate-50 text-slate-500 border-b border-slate-200">
                <tr>
                  <th class="px-3 py-2 font-medium">字段名</th>
                  <th class="px-3 py-2 font-medium">类型</th>
                  <th class="px-3 py-2 font-medium">说明</th>
                </tr>
              </thead>
              <tbody class="divide-y divide-slate-100 text-slate-700">
                <tr v-for="field in activePrimaryMethod.outputs" :key="field.name">
                  <td class="px-3 py-2 font-mono font-medium text-slate-900 whitespace-nowrap">{{ field.name }}</td>
                  <td class="px-3 py-2 font-mono text-slate-600 whitespace-nowrap">{{ field.type }}</td>
                  <td class="px-3 py-2 text-slate-600">{{ field.desc }}</td>
                </tr>
              </tbody>
            </table>
          </div>
        </div>

        <!-- Output Example -->
        <div class="space-y-2">
          <div class="flex items-center justify-between">
            <h3 class="text-xs font-semibold text-slate-900">返回示例</h3>
            <span class="text-[11px] font-mono text-slate-500">{{ activePrimaryMethod.outputTitle }}</span>
          </div>
          <pre class="rounded-lg bg-slate-900 p-3 text-xs text-slate-100 overflow-x-auto leading-relaxed"><code>{{ activePrimaryMethod.outputExample }}</code></pre>
        </div>

        <!-- Usage / cURL Example -->
        <div class="space-y-2">
          <div class="flex items-center justify-between">
            <div class="flex items-center gap-1.5 text-xs font-semibold text-slate-900">
              <Terminal class="h-3.5 w-3.5 text-slate-500" />
              <span>{{ activePrimaryMethod.exampleTitle }}</span>
            </div>
            <button
              type="button"
              class="inline-flex items-center gap-1 rounded-md border border-slate-200 bg-white px-2 py-1 text-[11px] font-medium text-slate-600 hover:bg-slate-50 cursor-pointer"
              @click="copyText(`primary-example-${activePrimaryMethod.id}`, activePrimaryMethod.exampleCode)"
            >
              <Check v-if="copiedKey === `primary-example-${activePrimaryMethod.id}`" class="h-3 w-3 text-emerald-600" />
              <Copy v-else class="h-3 w-3 text-slate-400" />
              <span>{{ copiedKey === `primary-example-${activePrimaryMethod.id}` ? '已复制' : activePrimaryMethod.copyExampleLabel }}</span>
            </button>
          </div>
          <pre class="rounded-lg bg-slate-900 p-3 text-xs text-emerald-300 overflow-x-auto leading-relaxed"><code>{{ activePrimaryMethod.exampleCode }}</code></pre>
        </div>

        <!-- Errors -->
        <div class="flex flex-wrap items-center gap-2 pt-1">
          <span class="text-xs font-medium text-slate-500">常见状态码：</span>
          <div
            v-for="err in activePrimaryMethod.errors"
            :key="err.status"
            class="inline-flex items-center gap-1.5 rounded-md border border-slate-200 bg-slate-50 px-2 py-1 text-[11px] text-slate-600"
          >
            <span class="font-mono font-semibold text-slate-900">{{ err.status }}</span>
            <span>{{ err.desc }}</span>
          </div>
        </div>
      </div>
    </section>

    <!-- Collapsible Advanced / Other Endpoints -->
    <section class="rounded-xl border border-slate-200 bg-white shadow-xs overflow-hidden">
      <button
        type="button"
        class="flex w-full items-center justify-between px-5 py-3 text-left text-xs font-medium text-slate-600 hover:bg-slate-50 transition-colors cursor-pointer"
        @click="showMore = !showMore"
      >
        <span>
          其他高级接口（元数据、文件流、压缩包、健康检查）
          <span class="ml-1 text-slate-400">· {{ extraEndpoints.length }} 个</span>
        </span>
        <ChevronUp v-if="showMore" class="h-4 w-4 text-slate-400" />
        <ChevronDown v-else class="h-4 w-4 text-slate-400" />
      </button>

      <div v-if="showMore" class="border-t border-slate-100 p-5 space-y-4">
        <div class="flex flex-wrap gap-1.5">
          <button
            v-for="ep in extraEndpoints"
            :key="ep.id"
            type="button"
            class="inline-flex items-center gap-1.5 rounded-lg border px-2.5 py-1.5 text-xs font-medium transition-colors cursor-pointer"
            :class="
              activeExtraId === ep.id
                ? 'border-slate-900 bg-slate-900 text-white'
                : 'border-slate-200 bg-white text-slate-700 hover:bg-slate-50'
            "
            @click="activeExtraId = ep.id"
          >
            <span
              class="rounded px-1 py-0.5 text-[10px] font-bold leading-none"
              :class="
                activeExtraId === ep.id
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

        <div class="rounded-lg border border-slate-200 bg-slate-50/50 p-4 space-y-4">
          <div class="flex flex-wrap items-center justify-between gap-2">
            <div class="flex flex-wrap items-center gap-2 min-w-0">
              <span
                class="rounded px-2 py-0.5 text-xs font-bold"
                :class="activeExtraEndpoint.method === 'POST' ? 'bg-blue-100 text-blue-800' : 'bg-emerald-100 text-emerald-800'"
              >
                {{ activeExtraEndpoint.method }}
              </span>
              <code class="font-mono text-xs font-semibold text-slate-900 break-all">
                {{ baseUrl }}{{ activeExtraEndpoint.path }}
              </code>
            </div>
            <button
              type="button"
              class="inline-flex items-center gap-1 rounded-md border border-slate-200 bg-white px-2 py-1 text-[11px] font-medium text-slate-600 hover:bg-slate-50 cursor-pointer shrink-0"
              @click="copyText(`url-${activeExtraEndpoint.id}`, `${baseUrl}${activeExtraEndpoint.path}`)"
            >
              <Check v-if="copiedKey === `url-${activeExtraEndpoint.id}`" class="h-3 w-3 text-emerald-600" />
              <Copy v-else class="h-3 w-3 text-slate-400" />
              <span>{{ copiedKey === `url-${activeExtraEndpoint.id}` ? '已复制' : '复制 URL' }}</span>
            </button>
          </div>

          <p class="text-xs text-slate-600">{{ activeExtraEndpoint.summary }}</p>

          <div v-if="activeExtraEndpoint.inputs.length > 0" class="overflow-x-auto rounded-lg border border-slate-200 bg-white">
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
                <tr v-for="param in activeExtraEndpoint.inputs" :key="`${param.in}-${param.name}`">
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

          <div class="space-y-1.5">
            <div class="flex items-center justify-between">
              <span class="text-xs font-semibold text-slate-800">响应示例</span>
              <span class="text-[11px] font-mono text-slate-500">{{ activeExtraEndpoint.outputTitle }}</span>
            </div>
            <pre class="rounded-lg bg-slate-900 p-3 text-xs text-slate-100 overflow-x-auto leading-relaxed"><code>{{ activeExtraEndpoint.outputExample }}</code></pre>
          </div>

          <div class="space-y-1.5">
            <div class="flex items-center justify-between">
              <span class="text-xs font-semibold text-slate-800">cURL 示例</span>
              <button
                type="button"
                class="inline-flex items-center gap-1 rounded-md border border-slate-200 bg-white px-2 py-1 text-[11px] font-medium text-slate-600 hover:bg-slate-50 cursor-pointer"
                @click="copyText(`curl-${activeExtraEndpoint.id}`, activeExtraEndpoint.curl(baseUrl))"
              >
                <Check v-if="copiedKey === `curl-${activeExtraEndpoint.id}`" class="h-3 w-3 text-emerald-600" />
                <Copy v-else class="h-3 w-3 text-slate-400" />
                <span>{{ copiedKey === `curl-${activeExtraEndpoint.id}` ? '已复制' : '复制命令' }}</span>
              </button>
            </div>
            <pre class="rounded-lg bg-slate-900 p-3 text-xs text-emerald-300 overflow-x-auto leading-relaxed"><code>{{ activeExtraEndpoint.curl(baseUrl) }}</code></pre>
          </div>
        </div>
      </div>
    </section>
  </div>
</template>
